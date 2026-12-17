package app.fullcontrol.data

/**
 * (A wake relay's code is the same with the prefix `FW1`: `parse(text, "FW1")`.)
 * What the agent's QR code holds, in one line of capitals: `FC1/<token>/<certificate fingerprint>/<port>/<address>[/<address>...]`.
 * (Capitals and these few characters keep the QR code small, see agent/pairing.go.) The phone reads it straight off
 * the PC's screen, so the certificate fingerprint can be trusted without the user comparing it by eye.
 * Plain Kotlin (no Android classes) so it can be unit tested on the JVM.
 */
data class PairingLink(val hosts: List<String>, val port: Int, val token: String, val fingerprint: String) {
    companion object {
        private val hex64 = Regex("[0-9a-fA-F]{64}")
        private val host = Regex("[0-9A-Za-z.\\-]{1,253}")

        /** Returns null for anything that is not a valid FullControl pairing code. */
        fun parse(text: String, prefix: String = "FC1"): PairingLink? {
            val parts = text.trim().split('/')
            if (parts.size < 5 || !parts[0].equals(prefix, ignoreCase = true)) return null
            val (token, fp, portText) = parts.subList(1, 4)
            val port = portText.toIntOrNull() ?: return null
            val hosts = parts.drop(4)
            if (!hex64.matches(token) || !hex64.matches(fp) || port !in 1..65535 || hosts.any { !host.matches(it) }) return null
            // The agent writes everything in capitals; the token and fingerprint are hex, and addresses are not case sensitive.
            return PairingLink(hosts.map { it.lowercase() }, port, token.lowercase(), fp.lowercase())
        }
    }
}
