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

    func refresh(_ start: Pc) async {
        if status[start.id] == nil { status[start.id] = .checking }
        let pc = pcs.first { $0.id == start.id } ?? start
        do {
            let info = try await client.info(pc)
            remember(pc, host: pc.host, addresses: info.addresses, macs: info.macs)
            if pcs.contains(where: { $0.id == pc.id }) { status[pc.id] = .online(info) }
        } catch {
            if case AgentError.unauthorized = error { if pcs.contains(where: { $0.id == pc.id }) { status[pc.id] = .offline }; return }
            if case AgentError.certMismatch = error { if pcs.contains(where: { $0.id == pc.id }) { status[pc.id] = .offline }; return }
            let found = await locate(pc)
            if pcs.contains(where: { $0.id == pc.id }) { status[pc.id] = found.map { .online($0) } ?? .offline }
        }
    }

    private var lastSearch: [String: Date] = [:]

    /// The PC stopped answering at its saved address (a restart can give it a new one). Try its other known addresses and its name,
    /// then search the home network for it by its certificate. If it is found the new address is saved.
    private func locate(_ pc: Pc) async -> AgentInfo? {
        let finder = AgentClient(timeout: 1.5)
        for host in pc.knownHosts where host != pc.host {
            var candidate = pc; candidate.host = host
            if let info = try? await finder.info(candidate) { remember(pc, host: host, addresses: info.addresses, macs: info.macs); return info }
        }
        if let last = lastSearch[pc.id], Date().timeIntervalSince(last) < 60 { return nil } // a PC that is simply switched off is not searched for every refresh
        lastSearch[pc.id] = Date()
        let quick = AgentClient(timeout: 0.7)
        let port = pc.port
        let address = await Discovery.find(fingerprint: pc.fingerprint, networks: Discovery.localNetworks(),
                                           except: Set(pc.knownHosts + [pc.host])) { try? await quick.fingerprintOf(host: $0, port: port) }
        guard let address else { return nil }
        var candidate = pc; candidate.host = address
        guard let info = try? await finder.info(candidate) else { return nil }
        remember(pc, host: address, addresses: info.addresses, macs: info.macs)
        return info
    }

    /// Saves `host` as the PC's address, and everything the PC says about its own addresses as other ways to find it.
    private func remember(_ pc: Pc, host: String, addresses: [String], macs: [String] = []) {
        guard let index = pcs.firstIndex(where: { $0.id == pc.id }) else { return }
        let known = Array(NSOrderedSet(array: [host] + addresses + pcs[index].knownHosts).array.compactMap { $0 as? String }.prefix(8))
        let cards = macs.isEmpty ? pcs[index].macs : macs // an older agent doesn't say: keep what was learned before
        if pcs[index].host == host && pcs[index].knownHosts == known && pcs[index].macs == cards { return }
        pcs[index].host = host
        pcs[index].knownHosts = known
        pcs[index].macs = cards
        store.save(pcs)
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
        pc.knownHosts = Array(NSOrderedSet(array: [host] + info.addresses).array.compactMap { $0 as? String })
        pc.macs = info.macs
        if let existing = pcs.firstIndex(where: { $0.fingerprint == fingerprint }) {
            pc = Pc(id: pcs[existing].id, name: info.name, host: host, port: port, token: token, fingerprint: fingerprint, knownHosts: pc.knownHosts, macs: pc.macs)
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
            do {
                let pc = try await add(host: host, port: link.port, token: link.token, fingerprint: link.fingerprint)
                remember(pc, host: host, addresses: link.hosts) // the code's other addresses and the PC's name are ways to find it again
                return pcs.first { $0.id == pc.id } ?? pc
            } catch { last = error }
        }
        throw last
    }

    /// The PC with its newest address: it may have been found again at a new one since a screen was opened.
    func current(_ pc: Pc) -> Pc { pcs.first { $0.id == pc.id } ?? pc }

    // MARK: Actions

    func power(_ pc: Pc, _ action: PowerAction) async {
        do {
            try await client.power(current(pc), action.rawValue)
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

    /// Wake-on-LAN: broadcasts the magic packet for the PC's network cards, then checks every 5 seconds (up to 3 minutes) so the
    /// PC turns green when it is back. Works only on the PC's own network, and only if the PC is set up for it.
    func wake(_ start: Pc) async {
        let pc = current(start)
        guard !pc.macs.isEmpty else {
            say("This app doesn't know \(pc.name)'s hardware address yet. Open it once while the PC is on, with agent 1.17 or newer.")
            return
        }
        await WakeOnLan.send(macs: pc.macs, networks: Discovery.localNetworks())
        say("Wake signal sent to \(pc.name)…")
        status[pc.id] = .checking
        for attempt in 1...36 {
            try? await Task.sleep(nanoseconds: 5_000_000_000)
            guard pcs.contains(where: { $0.id == pc.id }) else { return }
            await refresh(pc)
            if case .online = status[pc.id] { say("\(pc.name) is awake"); return }
            if attempt == 36 { say("\(pc.name) didn't wake up. Is Wake-on-LAN switched on in its BIOS and Windows, and is it on the same network?") }
        }
    }

    func sendInput(_ pc: Pc, _ event: InputEvent) async {
        do { try await client.input(current(pc), event.json) } catch { say(error.localizedDescription) }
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
