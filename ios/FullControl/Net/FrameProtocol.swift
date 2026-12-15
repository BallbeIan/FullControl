import Foundation

/// One message of the screen stream, as the agent sends it with `tiles=1&stamp=1`: either a whole JPEG (starts FF D8, replaces the
/// picture) or a tile packet holding only the rectangles that changed:
/// `"FCT1" u16 width u16 height u16 count` then per rectangle `u16 x, y, w, h  u32 length  <JPEG>` (big-endian). A packet with no
/// rectangles means "nothing changed". A stamped message is `"FCT2" u32 milliseconds` (the PC's clock at capture) in front of either.
/// See agent/tiles.go.
enum FrameProtocol {
    struct Tile: Equatable {
        let x: Int, y: Int, width: Int, height: Int
        let offset: Int, length: Int
    }

    struct Packet: Equatable {
        let width: Int, height: Int
        let tiles: [Tile]
    }

    private static func starts(_ b: [UInt8], with magic: String) -> Bool {
        let m = Array(magic.utf8)
        return b.count >= m.count && Array(b[0..<m.count]) == m
    }

    static func isStamped(_ b: [UInt8]) -> Bool { b.count > 8 && starts(b, with: "FCT2") }

    static func stampMillis(_ b: [UInt8]) -> Int64 {
        (Int64(b[4]) << 24) | (Int64(b[5]) << 16) | (Int64(b[6]) << 8) | Int64(b[7])
    }

    /// The message without its stamp.
    static func unstamped(_ b: [UInt8]) -> [UInt8] { isStamped(b) ? Array(b[8...]) : b }

    static func isTilePacket(_ b: [UInt8]) -> Bool { b.count >= 10 && starts(b, with: "FCT1") }

    /// Is this a whole JPEG (after the stamp, if any)? A whole picture replaces everything before it.
    static func isWhole(_ b: [UInt8]) -> Bool {
        let at = isStamped(b) ? 8 : 0
        return b.count > at + 1 && b[at] == 0xFF && b[at + 1] == 0xD8
    }

    /// Reads a tile packet, or returns nil if it is cut short or inconsistent (it is then ignored, never half-applied).
    static func parse(_ b: [UInt8]) -> Packet? {
        guard isTilePacket(b) else { return nil }
        func u16(_ at: Int) -> Int { (Int(b[at]) << 8) | Int(b[at + 1]) }
        func u32(_ at: Int) -> Int { (u16(at) << 16) | u16(at + 2) }
        let width = u16(4), height = u16(6), count = u16(8)
        var tiles: [Tile] = []
        var pos = 10
        for _ in 0..<count {
            guard pos + 12 <= b.count else { return nil }
            let length = u32(pos + 8)
            guard length <= b.count - pos - 12 else { return nil }
            let tile = Tile(x: u16(pos), y: u16(pos + 2), width: u16(pos + 4), height: u16(pos + 6), offset: pos + 12, length: length)
            guard tile.x + tile.width <= width, tile.y + tile.height <= height else { return nil }
            tiles.append(tile)
            pos += 12 + length
        }
        return Packet(width: width, height: height, tiles: tiles)
    }
}

/// Messages waiting for the screen to show them. A partial update must never be dropped on its own, but a whole picture makes
/// everything queued before it pointless, so when one arrives the older messages are discarded. A device that falls behind
/// (a burst of big changes) therefore skips straight to the newest picture instead of replaying seconds of old ones.
final class ScreenQueue {
    private var items: [[UInt8]] = []
    private var bytes = 0
    private let maxBytes: Int
    private let lock = NSLock()

    init(maxBytes: Int = 16 * 1024 * 1024) { self.maxBytes = maxBytes }

    func push(_ message: [UInt8]) {
        lock.lock(); defer { lock.unlock() }
        if FrameProtocol.isWhole(message) {
            items.removeAll()
            bytes = 0
        }
        items.append(message)
        bytes += message.count
    }

    func pop() -> [UInt8]? {
        lock.lock(); defer { lock.unlock() }
        guard !items.isEmpty else { return nil }
        let first = items.removeFirst()
        bytes -= first.count
        return first
    }

    var count: Int { lock.lock(); defer { lock.unlock() }; return items.count }
}
