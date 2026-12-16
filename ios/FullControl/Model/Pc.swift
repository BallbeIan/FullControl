import Foundation
import Security

/// A PC that was added: where it is, its token, and the fingerprint of its certificate (the only certificate trusted for it).
struct Pc: Identifiable, Equatable {
    let id: String
    var name: String
    var host: String
    var port: Int
    var token: String
    var fingerprint: String
    /// Every address this PC has been seen at (and its name), tried when `host` stops answering.
    var knownHosts: [String] = []
    /// The PC's network cards' hardware addresses, learned while it was online: what Wake-on-LAN needs.
    var macs: [String] = []
}

/// A saved command with a friendly name. Shortcuts are shared by all PCs.
struct Shortcut: Codable, Equatable, Hashable {
    var name: String
    var command: String
}

/// Stores the PCs. Everything but the token goes in UserDefaults; the token goes in the Keychain.
final class PcStore {
    private let defaults: UserDefaults
    private let service: String
    private let key = "pcs"

    private struct Stored: Codable {
        var id: String
        var name: String
        var host: String
        var port: Int
        var fingerprint: String
        var knownHosts: [String]?
        var macs: [String]?
    }

    init(defaults: UserDefaults = .standard, service: String = "app.fullcontrol.ios.tokens") {
        self.defaults = defaults
        self.service = service
    }

    func load() -> [Pc] {
        guard let data = defaults.data(forKey: key), let stored = try? JSONDecoder().decode([Stored].self, from: data) else { return [] }
        // A PC whose token can't be read stays in the list with an empty token ("needs pairing again"): dropping it here would delete it
        // for good at the next save, and the Keychain can fail for a moment (early after a restart, say).
        return stored.map { s in
            Pc(id: s.id, name: s.name, host: s.host, port: s.port, token: token(s.id) ?? "", fingerprint: s.fingerprint, knownHosts: s.knownHosts ?? [], macs: s.macs ?? [])
        }
    }

    func save(_ pcs: [Pc]) {
        let previous = (defaults.data(forKey: key).flatMap { try? JSONDecoder().decode([Stored].self, from: $0) }) ?? []
        for old in previous where !pcs.contains(where: { $0.id == old.id }) { deleteToken(old.id) }
        for pc in pcs where !pc.token.isEmpty { writeToken(pc.id, pc.token) } // an empty token is "could not be read": never overwrite the stored one with it
        let stored = pcs.map { Stored(id: $0.id, name: $0.name, host: $0.host, port: $0.port, fingerprint: $0.fingerprint, knownHosts: $0.knownHosts, macs: $0.macs) }
        defaults.set(try? JSONEncoder().encode(stored), forKey: key)
    }

    // MARK: Keychain

    private func query(_ id: String) -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: id]
    }

    private func readToken(_ id: String) -> String? {
        var q = query(id)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: AnyObject?
        guard SecItemCopyMatching(q as CFDictionary, &result) == errSecSuccess, let data = result as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    private func token(_ id: String) -> String? { readToken(id) ?? defaults.string(forKey: fallbackKey(id)) }

    /// Whether the last token went into the Keychain. If the Keychain refuses (some sideloaded or unsigned builds have no
    /// access to it) the token is kept in the app's own private storage instead, so the app still works.
    private(set) var usesKeychain = true
    private func fallbackKey(_ id: String) -> String { "token-\(id)" }

    private func writeToken(_ id: String, _ token: String) {
        let data = Data(token.utf8)
        var status = SecItemUpdate(query(id) as CFDictionary, [kSecValueData as String: data] as CFDictionary)
        if status == errSecItemNotFound {
            var add = query(id)
            add[kSecValueData as String] = data
            add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            status = SecItemAdd(add as CFDictionary, nil)
        }
        usesKeychain = status == errSecSuccess
        if usesKeychain { defaults.removeObject(forKey: fallbackKey(id)) } else { defaults.set(token, forKey: fallbackKey(id)) }
    }

    private func deleteToken(_ id: String) {
        SecItemDelete(query(id) as CFDictionary)
        defaults.removeObject(forKey: fallbackKey(id))
    }
}

final class ShortcutStore {
    private let defaults: UserDefaults
    private let key = "shortcuts"
    static let defaultShortcuts = [
        Shortcut(name: "Show IP address", command: "ipconfig"),
        Shortcut(name: "Running programs", command: "tasklist"),
        Shortcut(name: "Who is logged in", command: "whoami"),
    ]

    init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    func load() -> [Shortcut] {
        guard let data = defaults.data(forKey: key), let list = try? JSONDecoder().decode([Shortcut].self, from: data) else {
            return Self.defaultShortcuts
        }
        return list
    }

    func save(_ list: [Shortcut]) { defaults.set(try? JSONEncoder().encode(list), forKey: key) }
}
