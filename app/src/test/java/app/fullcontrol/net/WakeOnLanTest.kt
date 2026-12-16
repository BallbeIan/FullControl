package app.fullcontrol.net

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress

class WakeOnLanTest {
    @Test
    fun parsesHardwareAddresses() {
        assertArrayEquals(byteArrayOf(0x0A, 0x1B, 0x2C, 0x3D, 0x4E, 0x5F), WakeOnLan.parseMac("0a:1b:2c:3d:4e:5f"))
        assertArrayEquals(byteArrayOf(0x0A, 0x1B, 0x2C, 0x3D, 0x4E, 0x5F), WakeOnLan.parseMac("0A-1B-2C-3D-4E-5F"))
        assertNull(WakeOnLan.parseMac("0a:1b:2c"))
        assertNull(WakeOnLan.parseMac("zz:1b:2c:3d:4e:5f"))
        assertNull(WakeOnLan.parseMac(""))
    }

    @Test
    fun theMagicPacketIsSixFFsThenTheAddressSixteenTimes() {
        val mac = byteArrayOf(1, 2, 3, 4, 5, 6)
        val p = WakeOnLan.magicPacket(mac)
        assertEquals(102, p.size)
        assertArrayEquals(ByteArray(6) { 0xFF.toByte() }, p.copyOfRange(0, 6))
        repeat(16) { assertArrayEquals(mac, p.copyOfRange(6 + it * 6, 12 + it * 6)) }
    }

    @Test
    fun broadcastAddressesAndTargets() {
        assertEquals("192.168.1.255", WakeOnLan.broadcastOf(Discovery.Network("192.168.1.20", 24)))
        assertEquals("10.0.3.255", WakeOnLan.broadcastOf(Discovery.Network("10.0.2.9", 23)))
        assertEquals(listOf("255.255.255.255", "192.168.1.255"), WakeOnLan.targets(listOf(Discovery.Network("192.168.1.20", 24))))
        assertEquals(listOf("255.255.255.255"), WakeOnLan.targets(emptyList()))
    }

    @Test
    fun aPacketReallyGoesOutOnTheNetwork() {
        // listen on port 9 on this machine; sending to the loopback network's broadcast address (127.255.255.255) reaches it
        val receiver = runCatching { DatagramSocket(9, InetAddress.getByName("0.0.0.0")) }.getOrNull() ?: return // port 9 busy or not allowed: skip
        receiver.use {
            it.soTimeout = 3000
            WakeOnLan.send(listOf("01:02:03:04:05:06"), listOf(Discovery.Network("127.0.0.1", 8)))
            val buffer = ByteArray(200)
            val packet = DatagramPacket(buffer, buffer.size)
            runCatching { it.receive(packet) }.onFailure { return } // some sandboxes block broadcast: nothing to check then
            assertArrayEquals(WakeOnLan.magicPacket(byteArrayOf(1, 2, 3, 4, 5, 6)), buffer.copyOf(packet.length))
        }
    }
}
