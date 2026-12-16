package app.fullcontrol.net

import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress

/**
 * Wake-on-LAN: a "magic packet" (six 0xFF bytes, then the PC's hardware address sixteen times) broadcast on the local network.
 * A PC that is asleep or off, with Wake-on-LAN switched on, wakes when its network card sees it. It only reaches PCs on the same
 * network as this device. Plain Java so it can be unit tested.
 */
object WakeOnLan {
    /** "aa:bb:cc:dd:ee:ff" (or with dashes) to six bytes, or null if it isn't one. */
    fun parseMac(text: String): ByteArray? {
        val parts = text.trim().split(':', '-')
        if (parts.size != 6 || parts.any { it.length != 2 }) return null
        return runCatching { ByteArray(6) { parts[it].toInt(16).toByte() } }.getOrNull()
    }

    fun magicPacket(mac: ByteArray): ByteArray {
        require(mac.size == 6)
        return ByteArray(6) { 0xFF.toByte() } + ByteArray(16 * 6) { mac[it % 6] }
    }

    /** The address that reaches everyone on [network] (host bits all ones). */
    fun broadcastOf(network: Discovery.Network): String {
        val parts = network.address.split('.').map { it.toInt() }
        val own = parts.fold(0) { acc, p -> (acc shl 8) or p }
        val host = (1 shl (32 - network.prefix.coerceIn(8, 30))) - 1
        val b = own or host
        return "${b ushr 24 and 255}.${b ushr 16 and 255}.${b ushr 8 and 255}.${b and 255}"
    }

    /** Where to send: everyone, and each local network's own broadcast address (some routers drop the first). */
    fun targets(networks: List<Discovery.Network>): List<String> =
        (listOf("255.255.255.255") + networks.map(::broadcastOf)).distinct()

    /** Sends the packet for each of [macs] to every target, on the usual ports 9 and 7, three times (UDP can be lost). */
    fun send(macs: List<String>, networks: List<Discovery.Network>) {
        val packets = macs.mapNotNull(::parseMac).map(::magicPacket)
        if (packets.isEmpty()) return
        DatagramSocket().use { socket ->
            socket.broadcast = true
            repeat(3) {
                for (packet in packets) for (target in targets(networks)) for (port in intArrayOf(9, 7)) {
                    runCatching { socket.send(DatagramPacket(packet, packet.size, InetAddress.getByName(target), port)) }
                }
                Thread.sleep(150)
            }
        }
    }
}
