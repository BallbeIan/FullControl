import CoreGraphics
import Foundation
import SwiftUI

/// Keeps the live picture of a PC's screen coming: opens the stream, applies each message to the picture, reconnects
/// when the connection drops. Old agents without the stream are polled one picture at a time.
@MainActor
final class ScreenSession: ObservableObject {
    @Published private(set) var image: CGImage?
    @Published private(set) var problem: String?
    @Published private(set) var picturesPerSecond = 0
    @Published private(set) var delayMs: Int?

    private let model: AppModel
    private let pc: Pc
    private var loop: Task<Void, Never>?

    init(model: AppModel, pc: Pc) {
        self.model = model
        self.pc = pc
    }

    /// Wide enough to look sharp on this device's screen, not wider than the PC's agent will usefully send.
    static var wantedWidth: Int {
        let native = UIScreen.main.nativeBounds
        return min(max(Int(max(native.width, native.height)), 640), 1920)
    }

    func start() {
        guard loop == nil else { return }
        loop = Task { [weak self] in await self?.run() }
    }

    func stop() {
        loop?.cancel()
        loop = nil
    }

    private func run() async {
        let client = model.client
        let width = Self.wantedWidth
        var polling = false
        while !Task.isCancelled {
            if polling { await poll(client, width); return }
            do {
                let stream = try await client.openScreenStream(model.current(pc), width: width)
                problem = nil
                defer { stream.close() }
                try await read(stream)
            } catch AgentError.streamUnsupported {
                polling = true
                continue
            } catch is CancellationError {
                return
            } catch {
                problem = (error as? AgentError)?.errorDescription ?? "Lost connection to the computer"
                if case AgentError.unauthorized = error { return }
                if case AgentError.certMismatch = error { return }
                // The PC may have a new address after a restart: look for it before trying again.
                await model.refresh(pc)
            }
            try? await Task.sleep(nanoseconds: 700_000_000)
        }
    }

    /// Reads messages until the stream ends. The decoding happens off the main thread; only the finished picture is published.
    private func read(_ stream: ScreenStream) async throws {
        let assembler = FrameAssembler()
        let opened = Date()
        var baseline: Int64?
        var count = 0
        var counted = Date()
        while !Task.isCancelled {
            guard let raw = try await stream.next() else { throw AgentError.other("The PC closed the picture") }
            let stamp: Int64? = FrameProtocol.isStamped(raw) ? FrameProtocol.stampMillis(raw) : nil
            let message = FrameProtocol.unstamped(raw)
            let arrived = Int64(Date().timeIntervalSince(opened) * 1000)
            let shot: CGImage? = await Task.detached(priority: .userInitiated) { () -> CGImage? in
                assembler.apply(message) ? assembler.snapshot() : nil
            }.value
            if let shot { image = shot; problem = nil }
            count += 1
            if let stamp {
                let transit = arrived - stamp
                baseline = min(baseline ?? transit, transit)
                delayMs = Int(transit - (baseline ?? 0))
            }
            if Date().timeIntervalSince(counted) >= 1 {
                picturesPerSecond = count
                count = 0
                counted = Date()
            }
        }
    }

    private func poll(_ client: AgentClient, _ width: Int) async {
        while !Task.isCancelled {
            do {
                let bytes = try await client.screen(model.current(pc), width: width)
                if let cg = Self.decode(bytes) { image = cg; problem = nil }
            } catch {
                problem = (error as? AgentError)?.errorDescription ?? "Lost connection to the computer"
                try? await Task.sleep(nanoseconds: 1_000_000_000)
            }
            try? await Task.sleep(nanoseconds: 100_000_000)
        }
    }

    private static func decode(_ bytes: [UInt8]) -> CGImage? {
        guard let provider = CGDataProvider(data: Data(bytes) as CFData) else { return nil }
        return CGImage(jpegDataProviderSource: provider, decode: nil, shouldInterpolate: true, intent: .defaultIntent)
    }
}
