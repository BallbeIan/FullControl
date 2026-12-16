package app.fullcontrol.net

import java.net.Inet4Address
import java.net.NetworkInterface
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Finds a PC again when its address has changed (a restart can hand out a new one). The PC is recognised by its certificate
 * fingerprint, which never changes, so it can't be mistaken for another machine: every address on the phone's own network is
 * asked for its certificate and the one that matches is the PC. Plain Java so it can be unit tested.
 */
object Discovery {
    /** A network the device is on: its own address and how many leading bits are the network part. */
    data class Network(val address: String, val prefix: Int)

    private fun toInt(a: String): Int = a.split('.').fold(0) { acc, p -> (acc shl 8) or p.toInt() }
    private fun fromInt(v: Int) = "${v ushr 24 and 255}.${v ushr 16 and 255}.${v ushr 8 and 255}.${v and 255}"

    /** Home-network addresses only (not Tailscale's 100.64/10, not the mobile network's), which are where a PC can be found by scanning. */
    fun isHomeAddress(a: String): Boolean {
        val v = toInt(a)
        return (v ushr 24 == 10) || (v ushr 20 == 0xAC1) || (v ushr 16 == 0xC0A8)
    }

    /** Every other address on the same network, at most a /22 (1022 addresses) around [network]'s own address. */
    fun candidates(network: Network): List<String> {
        val prefix = network.prefix.coerceIn(22, 30)
        val own = toInt(network.address)
        val mask = (-1 shl (32 - prefix))
        val base = own and mask
        val size = 1 shl (32 - prefix)
        return (1 until size - 1).map { base + it }.filter { it != own }.map(::fromInt)
    }

    /** The networks this device is on that are worth scanning. */
    fun localNetworks(): List<Network> = runCatching {
        NetworkInterface.getNetworkInterfaces().toList().filter { runCatching { it.isUp && !it.isLoopback }.getOrDefault(false) }
            .flatMap { it.interfaceAddresses }
            .filter { it.address is Inet4Address && isHomeAddress(it.address.hostAddress ?: "0.0.0.0") }
            .map { Network(it.address.hostAddress!!, it.networkPrefixLength.toInt()) }
    }.getOrDefault(emptyList())

    /**
     * Asks every candidate address for its certificate fingerprint ([probe] returns it, or null if nothing answers) and returns
     * the address whose fingerprint is [fingerprint], or null. [except] are addresses already tried.
     */
    fun find(
        fingerprint: String,
        networks: List<Network>,
        except: Set<String> = emptySet(),
        threads: Int = 64,
        probe: (String) -> String?,
    ): String? {
        val addresses = networks.flatMap(::candidates).distinct().filter { it !in except }
        if (addresses.isEmpty()) return null
        val pool = Executors.newFixedThreadPool(threads.coerceAtMost(addresses.size)) { r -> Thread(r, "discovery").apply { isDaemon = true } }
        try {
            val found = java.util.concurrent.atomic.AtomicReference<String?>(null)
            val tasks = addresses.map { address ->
                pool.submit {
                    if (found.get() == null && runCatching { probe(address) }.getOrNull()?.equals(fingerprint, ignoreCase = true) == true) {
                        found.compareAndSet(null, address)
                    }
                }
            }
            for (t in tasks) {
                if (found.get() != null) break
                runCatching { t.get() }
            }
            return found.get()
        } finally {
            pool.shutdownNow()
            pool.awaitTermination(1, TimeUnit.SECONDS)
        }
    }
}
