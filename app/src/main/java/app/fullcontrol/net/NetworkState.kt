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

    /** One line for the top of the app. */
    fun headline() = when {
        !connected -> "Not connected to a network"
        else -> listOfNotNull(
            if (wifi) "Wi-Fi" else null, if (ethernet) "Ethernet" else null, if (mobile) "Mobile data" else null,
        ).ifEmpty { listOf("Connected") }.joinToString(" + ") + if (vpn) " · VPN on" else " · no VPN"
    }
}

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
            cm.registerNetworkCallback(NetworkRequest.Builder().build(), callback)
        } catch (e: Exception) {
            // no permission or no service: the state just stays "connected unknown" below
        }
        update { }
    }

    fun stop() {
        try { cm.unregisterNetworkCallback(callback) } catch (e: Exception) { }
    }
}
