package app.fullcontrol.net

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas

/**
 * One message of the screen stream, as the agent sends it with `tiles=1`: either a whole JPEG (starts FF D8, replaces the
 * picture) or a tile packet that holds only the rectangles that changed:
 * `"FCT1" u16 width u16 height u16 count` then per rectangle `u16 x, y, w, h  u32 length  <JPEG>` (big-endian).
 * A packet with no rectangles means "nothing changed". See agent/tiles.go.
 */
object FrameProtocol {
    class Tile(val x: Int, val y: Int, val width: Int, val height: Int, val offset: Int, val length: Int)
    class Packet(val width: Int, val height: Int, val tiles: List<Tile>)

    fun isTilePacket(b: ByteArray) = b.size >= 10 && b[0] == 'F'.code.toByte() && b[1] == 'C'.code.toByte() && b[2] == 'T'.code.toByte() && b[3] == '1'.code.toByte()

    /** Reads a tile packet, or returns null if it is cut short or inconsistent (it is then ignored, never half-applied). */
    fun parse(b: ByteArray): Packet? {
        if (!isTilePacket(b)) return null
        fun u16(at: Int) = ((b[at].toInt() and 0xFF) shl 8) or (b[at + 1].toInt() and 0xFF)
        fun u32(at: Int): Long = (u16(at).toLong() shl 16) or u16(at + 2).toLong()
        val width = u16(4)
        val height = u16(6)
        val count = u16(8)
        val tiles = ArrayList<Tile>(count)
        var pos = 10
        repeat(count) {
            if (pos + 12 > b.size) return null
            val length = u32(pos + 8)
            if (length > b.size - pos - 12) return null
            val tile = Tile(u16(pos), u16(pos + 2), u16(pos + 4), u16(pos + 6), pos + 12, length.toInt())
            if (tile.x + tile.width > width || tile.y + tile.height > height) return null
            tiles += tile
            pos += 12 + length.toInt()
        }
        return Packet(width, height, tiles)
    }
}

/** Keeps the picture of the PC's screen up to date from the stream's messages. Not thread-safe: use from one coroutine. */
class FrameAssembler {
    private var canvas: Bitmap? = null

    /** Applies one message. Returns a picture to show, or null if nothing changed (or the message could not be used). */
    fun apply(message: ByteArray): Bitmap? {
        if (!FrameProtocol.isTilePacket(message)) {
            val whole = BitmapFactory.decodeByteArray(message, 0, message.size, BitmapFactory.Options().apply { inMutable = true }) ?: return null
            canvas = whole
            return snapshot(whole)
        }
        val packet = FrameProtocol.parse(message) ?: return null
        val target = canvas ?: return null // rectangles with no picture to put them on: wait for the next whole picture
        if (target.width != packet.width || target.height != packet.height || packet.tiles.isEmpty()) return null
        val drawing = Canvas(target)
        for (t in packet.tiles) {
            val piece = BitmapFactory.decodeByteArray(message, t.offset, t.length) ?: continue
            drawing.drawBitmap(piece, t.x.toFloat(), t.y.toFloat(), null)
            piece.recycle()
        }
        return snapshot(target)
    }

    // The canvas keeps being drawn on, so what the screen shows must be a copy.
    private fun snapshot(b: Bitmap): Bitmap = b.copy(Bitmap.Config.ARGB_8888, false)
}
