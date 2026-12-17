package app.fullcontrol.net

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import java.net.InetAddress

/** What the phone is connected to right now. [vpn] is true while any VPN (Tailscale, for one) is up, on top of the others. */
data class NetworkState(val wifi: Boolean = false, val mobile: Boolean = false, val ethernet: Boolean = false, val vpn: Boolean = false) {
    val connected get() = wifi || mobile || ethernet || vpn
    val local get() = wifi || ethernet // on a network where a PC's own address can be reached directly

    /**
     * How the phone can reach the PCs, for the top of the app: [atHome] is true when it is on the same network as the PCs.
     * Good (green) when at home or when a VPN is on; bad (red) on another network without the VPN, or with no network at all.
     */
    fun reach(atHome: Boolean): Reach = when {
        !connected -> Reach("Not connected to a network", false)
        atHome && vpn -> Reach("On the same network as your PCs · VPN on", true)
        atHome -> Reach("On the same network as your PCs", true)
        vpn -> Reach("On another network · VPN on", true)
        else -> Reach("On another network · VPN off", false)
    }
}

data class Reach(val text: String, val good: Boolean)

/** How a PC's saved address is reached from the phone. */
enum class PathKind { Local, Vpn, Other }

object PcPath {
    /** A private LAN address is reached directly; Tailscale's 100.64.0.0/10 (and its IPv6 range, and *.ts.net) goes through the VPN. */
    fun kind(host: String): PathKind {
        val h = host.trim().trim('[', ']').lowercase()
        if (h.endsWith(".ts.net")) return PathKind.Vpn
        if (h.endsWith(".local") || h == "localhost") return PathKind.Local
        val bytes = parseLiteral(h) ?: return PathKind.Other
        if (bytes.size == 4) {
            val a = bytes[0].toInt() and 0xFF
            val b = bytes[1].toInt() and 0xFF
            return when {
                a == 100 && b in 64..127 -> PathKind.Vpn
                a == 10 || (a == 172 && b in 16..31) || (a == 192 && b == 168) || (a == 169 && b == 254) || a == 127 -> PathKind.Local
                else -> PathKind.Other
            }
        }
        val first = ((bytes[0].toInt() and 0xFF) shl 8) or (bytes[1].toInt() and 0xFF)
        return when {
            first == 0xfd7a -> PathKind.Vpn // Tailscale's fd7a:115c:a1e0::/48
            first and 0xfe00 == 0xfc00 || first and 0xffc0 == 0xfe80 -> PathKind.Local
            else -> PathKind.Other
        }
    }

    // Only literal addresses are parsed (a name would need a DNS lookup).
    private fun parseLiteral(h: String): ByteArray? {
        val v4 = Regex("^\\d{1,3}(\\.\\d{1,3}){3}$")
        if (!v4.matches(h) && !(h.contains(':') && h.all { it.isDigit() || it in 'a'..'f' || it == ':' || it == '.' })) return null
        return try { InetAddress.getByName(h).address } catch (e: Exception) { null }
    }

    /**
     * Whether the phone is on the same network as the PCs: one of its own home-network addresses is in the same subnet as one of the
     * saved addresses of a PC (or the relay). [phone] is a list of (address, prefix length). Null when no saved address is a plain
     * IPv4 one, so there is nothing to compare with.
     */
    fun onSameNetwork(savedHosts: List<String>, phone: List<Pair<String, Int>>): Boolean? {
        val saved = savedHosts.mapNotNull(::ipv4).filter { kind(it.second) == PathKind.Local }
        if (saved.isEmpty()) return null
        return phone.any { (addr, prefix) ->
            val mine = ipv4(addr) ?: return@any false
            val shift = 32 - prefix.coerceIn(1, 32)
            saved.any { (v, _) -> (v xor mine.first) ushr shift == 0 }
        }
    }

    private fun ipv4(host: String): Pair<Int, String>? {
        val m = Regex("^(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})$").find(host.trim()) ?: return null
        val parts = m.groupValues.drop(1).map { it.toInt() }
        if (parts.any { it > 255 }) return null
        return parts.fold(0) { acc, p -> (acc shl 8) or p } to host.trim()
    }

    /** What to tell the person about the way this PC is reached: the text, and whether it is a problem. */
    fun describe(host: String, net: NetworkState): Pair<String, Boolean> {
        if (!net.connected) return "No network" to true
        return when (kind(host)) {
            PathKind.Local ->
                if (net.local) "Direct, on the local network" to false
                else if (net.vpn) "Local address, but only a VPN is up" to true
                else "Local address, but the phone is not on Wi-Fi" to true
            PathKind.Vpn ->
                if (net.vpn) "Through the VPN" to false else "VPN address, but the VPN is off" to true
            PathKind.Other -> (if (net.vpn) "Other address, through the VPN or the internet" else "Other address") to false
        }
    }
}

/** Follows the phone's connections and reports each change. */
class NetworkMonitor(context: Context, private val onChange: (NetworkState) -> Unit) {
    private val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
    private val caps = HashMap<Network, NetworkCapabilities>()

    private val callback = object : ConnectivityManager.NetworkCallback() {
        override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) = update { caps[network] = capabilities }
        override fun onLost(network: Network) = update { caps.remove(network) }
    }

    private fun update(change: () -> Unit) {
        val state = synchronized(caps) {
            change()
            val all = caps.values
            NetworkState(
                wifi = all.any { it.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) && !it.hasTransport(NetworkCapabilities.TRANSPORT_VPN) },
                mobile = all.any { it.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) && !it.hasTransport(NetworkCapabilities.TRANSPORT_VPN) },
                ethernet = all.any { it.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) && !it.hasTransport(NetworkCapabilities.TRANSPORT_VPN) },
                vpn = all.any { it.hasTransport(NetworkCapabilities.TRANSPORT_VPN) },
            )
        }
        onChange(state)
    }

    fun start() {
        try {
            // A request leaves VPN networks out unless it says otherwise (it has NOT_VPN by default): without this Tailscale is never seen.
            val request = NetworkRequest.Builder().removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN).build()
            cm.registerNetworkCallback(request, callback)
        } catch (e: Exception) {
            // no permission or no service: the state just stays "connected unknown" below
        }
        update { }
    }

    fun stop() {
        try { cm.unregisterNetworkCallback(callback) } catch (e: Exception) { }
    }
}
