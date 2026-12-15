import Foundation
import SwiftUI

enum PcStatus: Equatable {
    case checking
    case online(AgentInfo)
    case offline
}

enum PowerAction: String, CaseIterable {
    case lock, sleep, restart, shutdown
    var title: String { rawValue.capitalized }
    var doing: String {
        switch self {
        case .lock: return "Locking"
        case .sleep: return "Putting to sleep"
        case .restart: return "Restarting"
        case .shutdown: return "Shutting down"
        }
    }
}

/// One thing done to the PC's screen. Positions are fractions (0 to 1) of the screen, so resolution doesn't matter.
enum InputEvent {
    case click(x: Double, y: Double, button: String, double: Bool)
    case scroll(dy: Int)
    case text(String)
    case key(String, modifiers: [String])

    var json: [String: Any] {
        switch self {
        case let .click(x, y, button, double): return ["type": "click", "x": x, "y": y, "button": button, "double": double]
        case let .scroll(dy): return ["type": "scroll", "dy": dy]
        case let .text(text): return ["type": "text", "text": text]
        case let .key(key, modifiers): return ["type": "key", "key": key, "modifiers": modifiers]
        }
    }
}

/// Everything the screens need: the saved PCs and their status, the shortcuts, and the actions on a PC.
@MainActor
final class AppModel: ObservableObject {
    @Published var pcs: [Pc] = []
    @Published var status: [String: PcStatus] = [:]
    @Published var shortcuts: [Shortcut] = []
    @Published var message: String?

    let client = AgentClient()
    private let store: PcStore
    private let shortcutStore: ShortcutStore
    private var messageTask: Task<Void, Never>?

    init(store: PcStore = PcStore(), shortcutStore: ShortcutStore = ShortcutStore()) {
        self.store = store
        self.shortcutStore = shortcutStore
        pcs = store.load()
        shortcuts = shortcutStore.load()
    }

    func say(_ text: String) {
        message = text
        messageTask?.cancel()
        messageTask = Task {
            try? await Task.sleep(nanoseconds: 3_500_000_000)
            if !Task.isCancelled { message = nil }
        }
    }

    // MARK: PCs

    func refreshAll() async {
        await withTaskGroup(of: Void.self) { group in
            for pc in pcs { group.addTask { await self.refresh(pc) } }
        }
    }

    func refresh(_ pc: Pc) async {
        if status[pc.id] == nil { status[pc.id] = .checking }
        do {
            let info = try await client.info(pc)
            if pcs.contains(where: { $0.id == pc.id }) { status[pc.id] = .online(info) }
        } catch {
            if pcs.contains(where: { $0.id == pc.id }) { status[pc.id] = .offline }
        }
    }

    func supports(_ pc: Pc, _ feature: String) -> Bool {
        if case let .online(info) = status[pc.id] { return info.capabilities.contains(feature) }
        return false
    }

    func remove(_ pc: Pc) {
        pcs.removeAll { $0.id == pc.id }
        status[pc.id] = nil
        store.save(pcs)
    }

    /// Adds (or, if the same certificate is already known, replaces) a PC after it has answered `/info`.
    func add(host: String, port: Int, token: String, fingerprint: String) async throws -> Pc {
        let draft = Pc(id: UUID().uuidString, name: host, host: host, port: port, token: token, fingerprint: fingerprint)
        let info = try await client.info(draft)
        var pc = draft
        pc.name = info.name
        if let existing = pcs.firstIndex(where: { $0.fingerprint == fingerprint }) {
            pc = Pc(id: pcs[existing].id, name: info.name, host: host, port: port, token: token, fingerprint: fingerprint)
            pcs[existing] = pc
        } else {
            pcs.append(pc)
        }
        status[pc.id] = .online(info)
        store.save(pcs)
        return pc
    }

    /// Pairs from a scanned QR code: tries each address until one answers with the pinned fingerprint.
    func pair(_ link: PairingLink) async throws -> Pc {
        var last: Error = AgentError.unreachable
        for host in link.hosts {
            do { return try await add(host: host, port: link.port, token: link.token, fingerprint: link.fingerprint) } catch { last = error }
        }
        throw last
    }

    // MARK: Actions

    func power(_ pc: Pc, _ action: PowerAction) async {
        do {
            try await client.power(pc, action.rawValue)
            if action == .lock {
                say("\(pc.name) is locked")
            } else {
                say("\(action.doing) \(pc.name)…")
                status[pc.id] = .offline
                if action == .restart {
                    // Keep checking (every 10 s, for up to 3 minutes) so the PC turns green when it is back.
                    for _ in 0..<18 {
                        try? await Task.sleep(nanoseconds: 10_000_000_000)
                        await refresh(pc)
                        if case .online = status[pc.id] { break }
                    }
                }
            }
        } catch {
            say(error.localizedDescription)
        }
    }

    func sendInput(_ pc: Pc, _ event: InputEvent) async {
        do { try await client.input(pc, event.json) } catch { say(error.localizedDescription) }
    }

    func saveShortcut(name: String, command: String) {
        shortcuts.removeAll { $0.name == name }
        shortcuts.append(Shortcut(name: name, command: command))
        shortcutStore.save(shortcuts)
    }

    func deleteShortcut(_ shortcut: Shortcut) {
        shortcuts.removeAll { $0 == shortcut }
        shortcutStore.save(shortcuts)
    }
}

func formatUptime(_ seconds: Int64) -> String {
    guard seconds >= 0 else { return "Unknown" }
    let days = seconds / 86400, hours = (seconds % 86400) / 3600, minutes = (seconds % 3600) / 60
    if days > 0 { return "\(days) d \(hours) h" }
    if hours > 0 { return "\(hours) h \(minutes) min" }
    return "\(minutes) min"
}
