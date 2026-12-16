import Darwin
import Foundation

/// Finds a PC again when its address has changed (a restart can hand out a new one). The PC is recognised by its certificate
/// fingerprint, which never changes, so it can't be mistaken for another machine: every address on the device's own network is
/// asked for its certificate and the one that matches is the PC.
enum Discovery {
    struct Network: Equatable {
        let address: String
        let prefix: Int
    }

    private static func toInt(_ a: String) -> UInt32? {
        let parts = a.split(separator: ".").compactMap { UInt32($0) }
        guard parts.count == 4, parts.allSatisfy({ $0 < 256 }) else { return nil }
        return parts.reduce(0) { ($0 << 8) | $1 }
    }

    private static func fromInt(_ v: UInt32) -> String { "\(v >> 24 & 255).\(v >> 16 & 255).\(v >> 8 & 255).\(v & 255)" }

    /// Home-network addresses only (not Tailscale's 100.64/10, not the mobile network's), which are where a PC can be found by scanning.
    static func isHomeAddress(_ a: String) -> Bool {
        guard let v = toInt(a) else { return false }
        return v >> 24 == 10 || v >> 20 == 0xAC1 || v >> 16 == 0xC0A8
    }

    /// Every other address on the same network, at most a /22 (1022 addresses) around the device's own address.
    static func candidates(_ network: Network) -> [String] {
        guard let own = toInt(network.address) else { return [] }
        let prefix = min(max(network.prefix, 22), 30)
        let mask = UInt32.max << UInt32(32 - prefix)
        let base = own & mask
        let size = UInt32(1) << UInt32(32 - prefix)
        return (1..<(size - 1)).map { base + $0 }.filter { $0 != own }.map(fromInt)
    }

    /// The networks this device is on that are worth scanning.
    static func localNetworks() -> [Network] {
        var list: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&list) == 0, let first = list else { return [] }
        defer { freeifaddrs(list) }
        var out: [Network] = []
        for p in sequence(first: first, next: { $0.pointee.ifa_next }) {
            let i = p.pointee
            guard let addr = i.ifa_addr, addr.pointee.sa_family == UInt8(AF_INET), let mask = i.ifa_netmask,
                  Int32(i.ifa_flags) & IFF_UP != 0, Int32(i.ifa_flags) & IFF_LOOPBACK == 0 else { continue }
            var host = [CChar](repeating: 0, count: Int(NI_MAXHOST))
            guard getnameinfo(addr, socklen_t(addr.pointee.sa_len), &host, socklen_t(host.count), nil, 0, NI_NUMERICHOST) == 0 else { continue }
            let address = String(cString: host)
            guard isHomeAddress(address) else { continue }
            let bits = mask.withMemoryRebound(to: sockaddr_in.self, capacity: 1) { UInt32(bigEndian: $0.pointee.sin_addr.s_addr).nonzeroBitCount }
            out.append(Network(address: address, prefix: bits))
        }
        return out
    }

    /// Asks every candidate address for its certificate fingerprint (`probe` returns it, or nil if nothing answers) and returns
    /// the address whose fingerprint is `fingerprint`, or nil. `except` are addresses already tried.
    static func find(fingerprint: String, networks: [Network], except: Set<String> = [], concurrency: Int = 64,
                     probe: @escaping @Sendable (String) async -> String?) async -> String? {
        let addresses = Array(Set(networks.flatMap(candidates))).filter { !except.contains($0) }.sorted()
        guard !addresses.isEmpty else { return nil }
        return await withTaskGroup(of: String?.self) { group in
            var next = 0
            func add() {
                guard next < addresses.count else { return }
                let address = addresses[next]; next += 1
                group.addTask { await probe(address)?.lowercased() == fingerprint.lowercased() ? address : nil }
            }
            for _ in 0..<min(concurrency, addresses.count) { add() }
            while let result = await group.next() {
                if let result { group.cancelAll(); return result }
                add()
            }
            return nil
        }
    }
}
