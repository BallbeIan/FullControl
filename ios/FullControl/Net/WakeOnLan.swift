import Darwin
import Foundation

/// Wake-on-LAN: a "magic packet" (six 0xFF bytes, then the PC's hardware address sixteen times) broadcast on the local network.
/// A PC that is asleep or off, with Wake-on-LAN switched on, wakes when its network card sees it. It only reaches PCs on the
/// same network as this device.
enum WakeOnLan {
    /// "aa:bb:cc:dd:ee:ff" (or with dashes) to six bytes, or nil if it isn't one.
    static func parseMac(_ text: String) -> [UInt8]? {
        let parts = text.trimmingCharacters(in: .whitespaces).split(omittingEmptySubsequences: false, whereSeparator: { $0 == ":" || $0 == "-" })
        guard parts.count == 6, parts.allSatisfy({ $0.count == 2 }) else { return nil }
        let bytes = parts.compactMap { UInt8($0, radix: 16) }
        return bytes.count == 6 ? bytes : nil
    }

    static func magicPacket(_ mac: [UInt8]) -> [UInt8] {
        precondition(mac.count == 6)
        return [UInt8](repeating: 0xFF, count: 6) + (0..<16).flatMap { _ in mac }
    }

    /// The address that reaches everyone on `network` (host bits all ones).
    static func broadcast(of network: Discovery.Network) -> String? {
        let parts = network.address.split(separator: ".").compactMap { UInt32($0) }
        guard parts.count == 4 else { return nil }
        let own = parts.reduce(UInt32(0)) { ($0 << 8) | $1 }
        let hostBits = UInt32(32 - min(max(network.prefix, 8), 30))
        let b = own | ((UInt32(1) << hostBits) - 1)
        return "\(b >> 24 & 255).\(b >> 16 & 255).\(b >> 8 & 255).\(b & 255)"
    }

    /// Where to send: everyone, and each local network's own broadcast address (some routers drop the first).
    static func targets(_ networks: [Discovery.Network]) -> [String] {
        var out = ["255.255.255.255"]
        for case let b? in networks.map(broadcast(of:)) where !out.contains(b) { out.append(b) }
        return out
    }

    /// Sends the packet for each of `macs` to every target, on the usual ports 9 and 7, three times (UDP can be lost).
    static func send(macs: [String], networks: [Discovery.Network]) async {
        let packets = macs.compactMap(parseMac).map(magicPacket)
        guard !packets.isEmpty else { return }
        let fd = socket(AF_INET, SOCK_DGRAM, 0)
        guard fd >= 0 else { return }
        defer { close(fd) }
        var on: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_BROADCAST, &on, socklen_t(MemoryLayout<Int32>.size))
        for _ in 0..<3 {
            for packet in packets {
                for target in targets(networks) {
                    for port in [UInt16(9), UInt16(7)] {
                        var addr = sockaddr_in()
                        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
                        addr.sin_family = sa_family_t(AF_INET)
                        addr.sin_port = port.bigEndian
                        inet_pton(AF_INET, target, &addr.sin_addr)
                        _ = withUnsafePointer(to: &addr) {
                            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                                sendto(fd, packet, packet.count, 0, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
                            }
                        }
                    }
                }
            }
            try? await Task.sleep(nanoseconds: 150_000_000)
        }
    }
}
