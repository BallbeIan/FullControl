package app.fullcontrol.data

import java.net.URI
import java.net.URLDecoder

/**
 * What the agent's QR code holds: `fullcontrol://pair?v=1&name=..&host=..&host=..&port=..&token=..&fp=..`.
 * The phone reads it straight off the PC's screen, so the certificate fingerprint can be trusted without the user
 * comparing it by eye. Plain Java (no Android classes) so it can be unit tested on the JVM.
 */
data class PairingLink(val name: String, val hosts: List<String>, val port: Int, val token: String, val fingerprint: String) {
    companion object {
        private val hex64 = Regex("[0-9a-fA-F]{64}")

        /** Returns null for anything that is not a valid FullControl pairing link. */
        fun parse(text: String): PairingLink? {
            val uri = runCatching { URI(text.trim()) }.getOrNull() ?: return null
            if (uri.scheme != "fullcontrol" || uri.host != "pair") return null
            val query = HashMap<String, MutableList<String>>()
            (uri.rawQuery ?: return null).split('&').forEach { pair ->
                val (k, v) = pair.split('=', limit = 2).let { it[0] to it.getOrElse(1) { "" } }
                query.getOrPut(URLDecoder.decode(k, "UTF-8")) { mutableListOf() } += URLDecoder.decode(v, "UTF-8")
            }
            val token = query["token"]?.firstOrNull() ?: return null
            val fp = query["fp"]?.firstOrNull() ?: return null
            val port = query["port"]?.firstOrNull()?.toIntOrNull() ?: return null
            val hosts = query["host"].orEmpty().map { it.trim() }.filter { it.isNotEmpty() }
            if (!hex64.matches(token) || !hex64.matches(fp) || port !in 1..65535 || hosts.isEmpty()) return null
            return PairingLink(query["name"]?.firstOrNull().orEmpty(), hosts, port, token, fp.lowercase())
        }
    }
}
