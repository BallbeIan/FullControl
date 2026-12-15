package app.fullcontrol.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayOutputStream

class FrameProtocolTest {
    private fun u16(o: ByteArrayOutputStream, v: Int) { o.write(v shr 8); o.write(v and 0xFF) }
    private fun u32(o: ByteArrayOutputStream, v: Int) { u16(o, v ushr 16); u16(o, v and 0xFFFF) }

    private fun packet(width: Int, height: Int, vararg tiles: Triple<IntArray, Int, Byte>): ByteArray {
        val o = ByteArrayOutputStream()
        o.write("FCT1".toByteArray())
        u16(o, width); u16(o, height); u16(o, tiles.size)
        for ((rect, length, fill) in tiles) {
            rect.forEach { u16(o, it) }
            u32(o, length)
            repeat(length) { o.write(fill.toInt()) }
        }
        return o.toByteArray()
    }

    @Test
    fun readsTheRectanglesOfAPacket() {
        val p = FrameProtocol.parse(packet(1280, 720, Triple(intArrayOf(16, 32, 64, 48), 5, 7), Triple(intArrayOf(0, 0, 16, 16), 3, 9)))
        assertNotNull(p)
        assertEquals(1280, p!!.width)
        assertEquals(720, p.height)
        assertEquals(2, p.tiles.size)
        with(p.tiles[0]) {
            assertEquals(listOf(16, 32, 64, 48, 5), listOf(x, y, width, height, length))
            assertEquals(10 + 12, offset)
        }
        assertEquals(10 + 12 + 5 + 12, p.tiles[1].offset)
    }

    @Test
    fun aHeartbeatHasNoRectangles() {
        val p = FrameProtocol.parse(packet(640, 360))!!
        assertTrue(p.tiles.isEmpty())
    }

    @Test
    fun aWholeJpegIsNotATilePacket() {
        assertFalse(FrameProtocol.isTilePacket(byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0, 0, 0, 0, 0, 0, 0, 0, 0)))
        assertNull(FrameProtocol.parse(byteArrayOf(0xFF.toByte(), 0xD8.toByte())))
    }

    @Test
    fun refusesDamagedPackets() {
        val good = packet(1280, 720, Triple(intArrayOf(0, 0, 16, 16), 20, 1))
        assertNull(FrameProtocol.parse(good.copyOf(good.size - 1))) // cut short
        assertNull(FrameProtocol.parse(packet(100, 100, Triple(intArrayOf(90, 0, 32, 16), 4, 1)))) // sticks out of the picture
        val lying = good.copyOf()
        lying[10 + 8] = 0x7F // a length far beyond the data
        assertNull(FrameProtocol.parse(lying))
    }

    @Test
    fun readsTheCaptureTimeStamp() {
        val stamped = "FCT2".toByteArray() + byteArrayOf(0, 0, 0x01, 0x2C) + packet(640, 360)
        assertTrue(FrameProtocol.isStamped(stamped))
        assertEquals(300L, FrameProtocol.stampMillis(stamped))
        assertFalse(FrameProtocol.isStamped(packet(640, 360)))
        assertFalse(FrameProtocol.isStamped(byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 1, 2, 3, 4, 5, 6, 7, 8, 9)))
    }

    private val jpeg = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 1, 2, 3, 4, 5, 6, 7, 8, 9)

    @Test
    fun aWholePictureMakesQueuedMessagesBeforeItObsolete() {
        val q = ScreenQueue()
        val tileA = packet(640, 360, Triple(intArrayOf(0, 0, 16, 16), 3, 1))
        val tileB = packet(640, 360, Triple(intArrayOf(16, 0, 16, 16), 3, 2))
        q.push(tileA); q.push(jpeg); q.push(tileB)
        // tileA is older than the whole picture, so it is gone; tileB came after it and must still be applied, in order
        assertTrue(q.pop().contentEquals(jpeg))
        assertTrue(q.pop().contentEquals(tileB))
        assertNull(q.pop())
    }

    @Test
    fun partialUpdatesAreNeverDroppedOnTheirOwn() {
        val q = ScreenQueue()
        repeat(50) { q.push(packet(640, 360, Triple(intArrayOf(0, 0, 16, 16), 3, it.toByte()))) }
        assertEquals(50, q.size())
    }

    @Test
    fun aStampedWholePictureCountsAsWhole() {
        val stamped = "FCT2".toByteArray() + byteArrayOf(0, 0, 0, 5) + jpeg
        val stampedTile = "FCT2".toByteArray() + byteArrayOf(0, 0, 0, 5) + packet(640, 360)
        assertTrue(FrameProtocol.isWhole(stamped))
        assertFalse(FrameProtocol.isWhole(stampedTile))
        val q = ScreenQueue()
        q.push(stampedTile); q.push(stamped)
        assertEquals(1, q.size())
    }

    @Test
    fun theQueueSaysWhenItIsFull() {
        val q = ScreenQueue(maxBytes = 150)
        q.push(packet(640, 360, Triple(intArrayOf(0, 0, 16, 16), 80, 1)))
        assertFalse(q.isFull())
        q.push(packet(640, 360, Triple(intArrayOf(0, 0, 16, 16), 80, 1)))
        assertTrue(q.isFull())
        q.pop()
        assertFalse(q.isFull())
    }
}
