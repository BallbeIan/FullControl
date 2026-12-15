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

    /** A stamped message starts "FCT2" + u32 milliseconds (the PC's clock since the stream began, at capture). */
    fun isStamped(b: ByteArray) = b.size > 8 && b[0] == 'F'.code.toByte() && b[1] == 'C'.code.toByte() && b[2] == 'T'.code.toByte() && b[3] == '2'.code.toByte()

    fun stampMillis(b: ByteArray): Long =
        ((b[4].toLong() and 0xFF) shl 24) or ((b[5].toLong() and 0xFF) shl 16) or ((b[6].toLong() and 0xFF) shl 8) or (b[7].toLong() and 0xFF)

    /** Is this message a whole JPEG (after the stamp, if any)? A whole picture replaces everything before it. */
    fun isWhole(b: ByteArray): Boolean {
        val at = if (isStamped(b)) 8 else 0
        return b.size > at + 1 && b[at] == 0xFF.toByte() && b[at + 1] == 0xD8.toByte()
    }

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

/**
 * Keeps the picture of the PC's screen up to date from the stream's messages. Not thread-safe: use from one coroutine.
 * The picture is one bitmap that partial updates are drawn onto. What is shown must be a [snapshot]: a bitmap changed in
 * place is not reliably redrawn by Android's graphics layer.
 */
class FrameAssembler {
    /** The current picture. A whole new picture replaces this object; partial updates change it in place. */
    var bitmap: Bitmap? = null
        private set

    /** A copy of the current picture, safe to hand to the screen. Call it from the same coroutine as [apply]. */
    fun snapshot(): Bitmap? = bitmap?.copy(Bitmap.Config.ARGB_8888, false)

    /** Applies one message. Returns true if the picture changed (false for a heartbeat or an unusable message). */
    fun apply(message: ByteArray): Boolean {
        if (!FrameProtocol.isTilePacket(message)) {
            val whole = BitmapFactory.decodeByteArray(message, 0, message.size, BitmapFactory.Options().apply { inMutable = true }) ?: return false
            bitmap = whole
            return true
        }
        val packet = FrameProtocol.parse(message) ?: return false
        val target = bitmap ?: return false // rectangles with no picture to put them on: wait for the next whole picture
        if (target.width != packet.width || target.height != packet.height || packet.tiles.isEmpty()) return false
        val drawing = Canvas(target)
        for (t in packet.tiles) {
            val piece = BitmapFactory.decodeByteArray(message, t.offset, t.length) ?: continue
            drawing.drawBitmap(piece, t.x.toFloat(), t.y.toFloat(), null)
            piece.recycle()
        }
        return true
    }
}

/**
 * Messages waiting for the screen to show them. A partial update must never be dropped on its own, but a whole picture makes
 * everything queued before it pointless, so when one arrives the older messages are discarded. A phone that falls behind
 * (a burst of big changes) therefore skips straight to the newest picture instead of replaying seconds of old ones.
 */
class ScreenQueue(private val maxBytes: Int = 16 * 1024 * 1024) {
    private val items = ArrayDeque<ByteArray>()
    private var bytes = 0

    @Synchronized
    fun push(message: ByteArray) {
        if (FrameProtocol.isWhole(message)) {
            items.clear()
            bytes = 0
        }
        items.addLast(message)
        bytes += message.size
    }

    @Synchronized
    fun pop(): ByteArray? = items.removeFirstOrNull()?.also { bytes -= it.size }

    /** Too much is waiting: the reader should pause (the PC is then held back by TCP) until it is shown. */
    @Synchronized
    fun isFull() = bytes > maxBytes

    @Synchronized
    fun size() = items.size
}
