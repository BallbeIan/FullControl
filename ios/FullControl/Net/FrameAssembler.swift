import CoreGraphics
import Foundation
import ImageIO

/// Keeps the picture of the PC's screen up to date from the stream's messages (see FrameProtocol). Not thread-safe:
/// use it from one task. The picture is one bitmap that partial updates are drawn onto; what is shown is a snapshot of it.
final class FrameAssembler {
    private var canvas: CGContext?
    private(set) var width = 0
    private(set) var height = 0

    private static func decode(_ data: Data) -> CGImage? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        return CGImageSourceCreateImageAtIndex(source, 0, nil)
    }

    private static func makeCanvas(width: Int, height: Int) -> CGContext? {
        CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
            space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedFirst.rawValue | CGBitmapInfo.byteOrder32Little.rawValue
        )
    }

    /// Applies one message (stamp already removed). Returns true if the picture changed.
    func apply(_ message: [UInt8]) -> Bool {
        if !FrameProtocol.isTilePacket(message) {
            guard let image = Self.decode(Data(message)), let context = Self.makeCanvas(width: image.width, height: image.height) else { return false }
            context.draw(image, in: CGRect(x: 0, y: 0, width: image.width, height: image.height))
            canvas = context
            width = image.width
            height = image.height
            return true
        }
        guard let packet = FrameProtocol.parse(message), let context = canvas,
              packet.width == width, packet.height == height, !packet.tiles.isEmpty else { return false }
        for tile in packet.tiles {
            let bytes = Data(message[tile.offset..<(tile.offset + tile.length)])
            guard let piece = Self.decode(bytes) else { continue }
            // CoreGraphics counts y from the bottom; the protocol counts from the top.
            context.draw(piece, in: CGRect(x: tile.x, y: height - tile.y - tile.height, width: tile.width, height: tile.height))
        }
        return true
    }

    /// A copy of the current picture, safe to hand to the screen.
    func snapshot() -> CGImage? { canvas?.makeImage() }
}
