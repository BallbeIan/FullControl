package app.fullcontrol.net

import android.annotation.SuppressLint
import app.fullcontrol.data.Pc
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URL
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLException
import javax.net.ssl.SSLSocket
import javax.net.ssl.X509TrustManager

/** What the agent says about its PC (`GET /info`). [uptimeSeconds] is -1 when unknown. */
data class AgentInfo(
    val name: String,
    val os: String,
    val arch: String,
    val agentVersion: String,
    val uptimeSeconds: Long,
    /** What the agent can do, e.g. "power". Empty for agents older than 0.5. */
    val capabilities: Set<String> = emptySet(),
    /** The PC's addresses as it sees them now (agent 1.15 and newer). */
    val addresses: List<String> = emptyList(),
    /** Hardware addresses of the PC's network cards, for Wake-on-LAN (agent 1.17 and newer). */
    val macs: List<String> = emptyList(),
)

/** Why talking to an agent failed. */
sealed class AgentError(message: String, cause: Throwable? = null) : Exception(message, cause) {
    /** Nothing answered: wrong address, PC off, agent not running, or no network. */
    class Unreachable(cause: Throwable? = null) : AgentError("Could not reach the PC", cause)

    /** The agent answered but rejected the token. */
    class Unauthorized : AgentError("The token was rejected")

    /** The certificate is not the one that was confirmed when the PC was added. */
    class CertMismatch : AgentError("The PC's certificate has changed")

    /** The agent is an older version without the live screen stream (the app then asks for one picture at a time). */
    class StreamUnsupported : AgentError("This PC's agent has no live stream")

    class Other(message: String) : AgentError(message)
}

/**
 * Talks to the FullControl agent over HTTPS. The agent's certificate is self-signed, so instead of the system's
 * trust store every request is pinned to the SHA-256 fingerprint stored with the PC. Uses only plain Java APIs so it
 * can be tested on a desktop JVM.
 */
class AgentClient(private val timeoutMs: Int = 4000) {

    /**
     * Connects, completes the TLS handshake and returns the certificate fingerprint. Sends no HTTP request, so no
     * token leaves the phone before the user has confirmed the fingerprint.
     */
    fun fingerprintOf(host: String, port: Int): String {
        val context = SSLContext.getInstance("TLS").apply { init(null, arrayOf(ReadOnlyTrust), null) }
        val plain = Socket()
        try {
            plain.connect(InetSocketAddress(host, port), timeoutMs)
            plain.soTimeout = timeoutMs
            val ssl = context.socketFactory.createSocket(plain, host, port, true) as SSLSocket
            ssl.use {
                it.startHandshake()
                return sha256Hex(it.session.peerCertificates[0].encoded)
            }
        } catch (e: IOException) {
            plain.close()
            throw AgentError.Unreachable(e)
        }
    }

    /** `GET /info`, authenticated with the PC's token and pinned to its fingerprint. */
    fun info(pc: Pc): AgentInfo {
        val reply = call(pc, "GET", "/info")
        if (reply.code != 200) throw AgentError.Other("The PC answered with error ${reply.code}")
        try {
            val json = JSONObject(reply.text)
            val capabilities = json.optJSONArray("capabilities")
            return AgentInfo(
                name = json.optString("name", pc.host),
                os = json.optString("os"),
                arch = json.optString("arch"),
                agentVersion = json.optString("agentVersion"),
                uptimeSeconds = json.optLong("uptimeSeconds", -1),
                capabilities = if (capabilities == null) emptySet() else (0 until capabilities.length()).map { capabilities.getString(it) }.toSet(),
                addresses = json.optJSONArray("addresses")?.let { a -> (0 until a.length()).map { a.getString(it) } } ?: emptyList(),
                macs = json.optJSONArray("macs")?.let { a -> (0 until a.length()).map { a.getString(it) } } ?: emptyList(),
            )
        } catch (e: org.json.JSONException) {
            throw AgentError.Other("The PC sent an unexpected reply")
        }
    }

    /**
     * `POST /power/<action>` (lock, sleep, restart, shutdown). The agent answers first and acts a moment later, so a
     * successful return means "accepted", not "done".
     */
    fun power(pc: Pc, action: String) {
        val reply = call(pc, "POST", "/power/$action")
        when (reply.code) {
            200 -> Unit
            404 -> throw AgentError.Other("This PC's agent doesn't know that action. Update the agent on the PC.")
            501 -> throw AgentError.Other("This PC can't do that.")
            else -> throw AgentError.Other("The PC answered with error ${reply.code}")
        }
    }

    /** What came back from a command. [timedOut] and [truncated] say the output is incomplete. */
    data class RunReply(val output: String, val exitCode: Int, val timedOut: Boolean, val truncated: Boolean)

    /** `POST /run`: runs a command on the PC with cmd.exe (or PowerShell, [shell] = "powershell", agent 1.26 and newer) and returns what it printed. */
    fun run(pc: Pc, command: String, timeoutSeconds: Int = 30, shell: String = "cmd"): RunReply {
        val body = JSONObject().put("command", command).put("shell", shell).put("timeoutSeconds", timeoutSeconds).toString()
        // The PC may use the whole timeout, so wait a little longer than that for the answer.
        val reply = call(pc, "POST", "/run", body, readTimeoutMs = (timeoutSeconds + 5) * 1000)
        when (reply.code) {
            200 -> Unit
            400 -> throw AgentError.Other(reply.text.trim().ifEmpty { "The PC didn't understand that command." })
            404 -> throw AgentError.Other("This PC's agent doesn't know that. Update the agent on the PC.")
            501 -> throw AgentError.Other("This PC can't run commands.")
            else -> throw AgentError.Other("The PC answered with error ${reply.code}")
        }
        try {
            val json = JSONObject(reply.text)
            return RunReply(
                output = json.optString("output"),
                exitCode = json.optInt("exitCode"),
                timedOut = json.optBoolean("timedOut"),
                truncated = json.optBoolean("truncated"),
            )
        } catch (e: org.json.JSONException) {
            throw AgentError.Other("The PC sent an unexpected reply")
        }
    }

    /** What the PC's clipboard holds (text only). [truncated] means it was longer than 1 MB and was cut. */
    data class ClipboardReply(val text: String, val truncated: Boolean)

    /** `GET /clipboard`: the text on the PC's clipboard (agent 1.28 and newer). Empty if it holds no text. */
    fun getClipboard(pc: Pc): ClipboardReply {
        val reply = call(pc, "GET", "/clipboard", readTimeoutMs = 10_000)
        clipboardErrors(reply)
        try {
            val json = JSONObject(reply.text)
            return ClipboardReply(json.optString("text"), json.optBoolean("truncated"))
        } catch (e: org.json.JSONException) {
            throw AgentError.Other("The PC sent an unexpected reply")
        }
    }

    /** `POST /clipboard`: puts [text] on the PC's clipboard (agent 1.28 and newer). */
    fun setClipboard(pc: Pc, text: String) {
        clipboardErrors(call(pc, "POST", "/clipboard", JSONObject().put("text", text).toString(), readTimeoutMs = 10_000))
    }

    private fun clipboardErrors(reply: Reply) {
        when (reply.code) {
            200 -> Unit
            404 -> throw AgentError.Other("This PC's agent doesn't have a clipboard yet. Update the agent on the PC.")
            413 -> throw AgentError.Other("That text is too long. The limit is 1 MB.")
            501 -> throw AgentError.Other("This PC can't share its clipboard.")
            503 -> throw AgentError.Other(reply.text.trim().ifEmpty { "The PC's desktop isn't available right now." })
            else -> throw AgentError.Other(reply.text.trim().ifEmpty { "The PC answered with error ${reply.code}" })
        }
    }

    /** `GET /screen`: one JPEG picture of the PC's screen, at most [width] pixels wide. */
    fun screen(pc: Pc, width: Int, quality: Int = 60): ByteArray {
        val reply = call(pc, "GET", "/screen?width=$width&quality=$quality", readTimeoutMs = 10_000)
        when (reply.code) {
            200 -> return reply.bytes
            404 -> throw AgentError.Other("This PC's agent doesn't know that. Update the agent on the PC.")
            501 -> throw AgentError.Other("This PC can't show its screen.")
            503 -> throw AgentError.Other(reply.text.trim().ifEmpty { "The PC's screen isn't available right now." })
            else -> throw AgentError.Other("The PC answered with error ${reply.code}")
        }
    }

    /**
     * `GET /screen/stream`: a live connection that delivers one JPEG picture after another (each preceded by its length), as
     * fast as the PC can make them and the network can carry them. Much smoother than asking for pictures one by one, because
     * there is no round trip per picture. Throws [AgentError.StreamUnsupported] if the agent is too old to have it.
     * Close the returned stream to hang up (it can be closed from any thread, which also wakes a read that is waiting).
     */
    fun openScreenStream(pc: Pc, width: Int, quality: Int = 92): ScreenStream {
        // An unchanged screen is sent again only every 2 seconds, so a quiet 8 seconds means the connection is dead.
        val connection = open(pc, "GET", "/screen/stream?width=$width&quality=$quality&fps=30&ack=1&tiles=1&stamp=1", readTimeoutMs = 8_000)
        try {
            when (val code = connection.responseCode) {
                200 -> {
                    // An agent that knows about acknowledgements names the stream; an older one doesn't, and then none are sent.
                    val id = connection.getHeaderField("X-Stream-Id")
                    val ackStats = AckStats()
                    return ScreenStream(connection, java.io.DataInputStream(connection.inputStream.buffered(64 * 1024)), id?.let { acknowledger(pc, it, ackStats) }, ackStats, id != null)
                }
                401 -> throw AgentError.Unauthorized()
                404 -> throw AgentError.StreamUnsupported()
                501 -> throw AgentError.Other("This PC can't show its screen.")
                503 -> throw AgentError.Other((connection.errorStream?.use { String(it.readBytes()) } ?: "").trim().ifEmpty { "The PC's screen isn't available right now." })
                else -> throw AgentError.Other("The PC answered with error $code")
            }
        } catch (e: SSLException) {
            connection.disconnect()
            throw if (e.hasCause<PinMismatch>()) AgentError.CertMismatch() else AgentError.Unreachable(e)
        } catch (e: IOException) {
            connection.disconnect()
            throw AgentError.Unreachable(e)
        } catch (e: AgentError) {
            connection.disconnect()
            throw e
        }
    }

    /** An open screen stream, see [openScreenStream]. */
    class ScreenStream internal constructor(
        private val connection: HttpsURLConnection,
        private val input: java.io.DataInputStream,
        private val acknowledge: ((Long) -> Unit)?,
        val acks: AckStats = AckStats(),
        /** Does the agent take acknowledgements (agent 1.2 and newer)? */
        val acknowledged: Boolean = false,
    ) : java.io.Closeable {
        private var received = 0L

        /**
         * The next picture (JPEG bytes), or null if the PC ended the stream. Each picture is acknowledged to the PC, which
         * keeps only a few pictures in flight: without that, pictures a slow link can't carry pile up in buffers and the
         * phone shows the screen as it was many seconds ago.
         */
        fun next(): ByteArray? {
            try {
                val length = try { input.readInt() } catch (e: java.io.EOFException) { return null }
                if (length !in 1..MAX_FRAME_BYTES) throw AgentError.Other("The PC sent a broken picture")
                val picture = ByteArray(length).also { input.readFully(it) }
                acknowledge?.invoke(++received)
                return picture
            } catch (e: IOException) {
                throw AgentError.Unreachable(e)
            }
        }

        override fun close() = connection.disconnect()
    }

    /** What [linkTest] found out about the network between the phone and the PC. */
    class LinkTest(val pingMs: Long, val downloadKilobytes: Int, val downloadMs: Long, val bigKilobytes: Int = 0, val bigMs: Long = 0) {
        val megabitsPerSecond: Double get() = downloadKilobytes * 1024.0 * 8 / 1_000_000 / (downloadMs.coerceAtLeast(1) / 1000.0)
        /** A longer download, which gets past TCP's slow start and so is closer to what a running stream can use. */
        val bigMegabitsPerSecond: Double get() = bigKilobytes * 1024.0 * 8 / 1_000_000 / (bigMs.coerceAtLeast(1) / 1000.0)
    }

    /**
     * Times a few tiny requests (the delay) and one plain download of [kilobytes] KB, over the same connection path the
     * picture stream uses. If the download is slow, the network is the problem; if it is fast but the stream is slow, the
     * stream is.
     */
    fun linkTest(pc: Pc, kilobytes: Int = 256, bigKilobytes: Int = BIG_TEST_KB): LinkTest {
        val pings = (1..5).map {
            val started = System.nanoTime()
            call(pc, "GET", "/ping")
            (System.nanoTime() - started) / 1_000_000
        }.sorted()
        val started = System.nanoTime()
        val reply = call(pc, "GET", "/speedtest?kb=$kilobytes", readTimeoutMs = 60_000)
        val took = (System.nanoTime() - started) / 1_000_000
        if (reply.code == 404) throw AgentError.Other("This PC's agent is too old for the speed test. Update it.")
        if (reply.code != 200) throw AgentError.Other("The speed test answered with error ${reply.code}")
        val bigStarted = System.nanoTime()
        val big = call(pc, "GET", "/speedtest?kb=$bigKilobytes", readTimeoutMs = 60_000)
        val bigTook = (System.nanoTime() - bigStarted) / 1_000_000
        return LinkTest(pings[pings.size / 2], reply.bytes.size / 1024, took, if (big.code == 200) big.bytes.size / 1024 else 0, bigTook)
    }

    private val ackThread = java.util.concurrent.Executors.newSingleThreadExecutor { r -> Thread(r, "screen-acks").apply { isDaemon = true } }

    /**
     * Sends "I have received n pictures" for a stream, on its own thread so reading never waits for it. If acknowledgements
     * are produced faster than they can be sent, only the newest one is sent (they are cumulative).
     */
    /** How the acknowledgements of one stream went, for the Speed readout. */
    class AckStats {
        val ok = java.util.concurrent.atomic.AtomicLong()
        val failed = java.util.concurrent.atomic.AtomicLong()
        @Volatile var lastError: String? = null
        @Volatile var lastMs = 0L
        /** What the PC says it spends its time on, from the acknowledgement replies: "capture=5;encode=20;write=300;wait=1800" (ms). */
        @Volatile var agentStats: String? = null
    }

    private fun acknowledger(pc: Pc, id: String, stats: AckStats): (Long) -> Unit {
        val latest = java.util.concurrent.atomic.AtomicLong()
        val sentUpTo = java.util.concurrent.atomic.AtomicLong()
        val busy = java.util.concurrent.atomic.AtomicBoolean(false)
        fun pump() {
            ackThread.execute {
                try {
                    while (true) {
                        val n = latest.get()
                        if (n <= sentUpTo.get()) break
                        val started = System.nanoTime()
                        val reply = call(pc, "POST", "/screen/ack?id=${java.net.URLEncoder.encode(id, "UTF-8")}&n=$n")
                        stats.lastMs = (System.nanoTime() - started) / 1_000_000
                        reply.agentStats?.let { stats.agentStats = it }
                        if (reply.code == 204) stats.ok.incrementAndGet() else {
                            stats.failed.incrementAndGet()
                            stats.lastError = "answer ${reply.code}"
                        }
                        sentUpTo.set(n)
                    }
                } catch (e: Exception) {
                    // a lost acknowledgement is harmless: the next one covers it, and the PC stops waiting after 2 seconds
                    stats.failed.incrementAndGet()
                    stats.lastError = e.message ?: e.javaClass.simpleName
                    sentUpTo.set(latest.get())
                } finally {
                    busy.set(false)
                    if (latest.get() > sentUpTo.get() && busy.compareAndSet(false, true)) pump()
                }
            }
        }
        return { n ->
            latest.set(n)
            if (busy.compareAndSet(false, true)) pump()
        }
    }

    /** `POST /input`: one click, scroll, piece of typing or key press, as JSON. */
    fun input(pc: Pc, event: JSONObject) {
        val reply = call(pc, "POST", "/input", event.toString())
        when (reply.code) {
            200 -> Unit
            400, 500 -> throw AgentError.Other(reply.text.trim().ifEmpty { "The PC refused that." })
            404 -> throw AgentError.Other("This PC's agent doesn't know that. Update the agent on the PC.")
            501 -> throw AgentError.Other("This PC can't be controlled from here.")
            else -> throw AgentError.Other("The PC answered with error ${reply.code}")
        }
    }

    /** `GET /info` on a wake relay: confirms it answers with the right certificate and token, and really is a relay. */
    fun relayInfo(relay: Pc) {
        val reply = call(relay, "GET", "/info")
        if (reply.code != 200 || !runCatching { JSONObject(reply.text).optBoolean("relay") }.getOrDefault(false)) {
            throw AgentError.Other("That is not a FullControl wake relay.")
        }
    }

    /** `POST /wake` on a wake relay: it broadcasts the wake packet for each hardware address on the home network. */
    fun relayWake(relay: Pc, macs: List<String>) {
        val reply = call(relay, "POST", "/wake", JSONObject().put("macs", JSONArray(macs)).toString(), readTimeoutMs = 10_000)
        when (reply.code) {
            200 -> Unit
            429 -> throw AgentError.Other("The relay says too many wake requests, try again in a minute.")
            else -> throw AgentError.Other(reply.text.trim().ifEmpty { "The relay answered with error ${reply.code}" })
        }
    }

    private class Reply(val code: Int, val bytes: ByteArray, val agentStats: String? = null) {
        val text: String get() = String(bytes, Charsets.UTF_8)
    }

    // One TLS setup per pinned fingerprint, so connections can be reused between requests (important for live screen
    // view, which asks for many pictures a second).
    private val factories = java.util.concurrent.ConcurrentHashMap<String, javax.net.ssl.SSLSocketFactory>()

    private fun factoryFor(fingerprint: String) = factories.getOrPut(fingerprint.lowercase()) {
        SSLContext.getInstance("TLS").apply { init(null, arrayOf(PinnedTrust(fingerprint)), null) }.socketFactory
    }

    /** One authenticated, pinned HTTPS request. A 401 becomes [AgentError.Unauthorized]; other codes are returned. */
    private fun open(pc: Pc, method: String, path: String, readTimeoutMs: Int): HttpsURLConnection {
        val connection = URL("https://${hostPart(pc.host)}:${pc.port}$path").openConnection() as HttpsURLConnection
        connection.sslSocketFactory = factoryFor(pc.fingerprint)
        // Safe to accept any name: the certificate itself is pinned, which is stricter than a name check.
        connection.hostnameVerifier = HostnameVerifier { _, _ -> true }
        connection.connectTimeout = timeoutMs
        connection.readTimeout = readTimeoutMs
        connection.instanceFollowRedirects = false // the token must only ever go to the pinned PC
        connection.requestMethod = method
        connection.setRequestProperty("Authorization", "Bearer ${pc.token}")
        return connection
    }

    private fun call(pc: Pc, method: String, path: String, body: String? = null, readTimeoutMs: Int = timeoutMs): Reply {
        val connection = open(pc, method, path, readTimeoutMs)
        if (body != null) {
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json")
            connection.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
        }
        try {
            val code = connection.responseCode
            if (code == 401) throw AgentError.Unauthorized()
            val stream = if (code in 200..299) connection.inputStream else connection.errorStream
            return Reply(code, stream?.use { it.readBytes() } ?: ByteArray(0), connection.getHeaderField("X-FC-Stats"))
        } catch (e: SSLException) {
            throw if (e.hasCause<PinMismatch>()) AgentError.CertMismatch() else AgentError.Unreachable(e)
        } catch (e: IOException) {
            throw AgentError.Unreachable(e)
        }
    }

    private class PinMismatch : CertificateException("Certificate does not match the pinned fingerprint")

    private class PinnedTrust(pin: String) : X509TrustManager {
        private val pin = pin.lowercase()

        @SuppressLint("CustomX509TrustManager") // deliberate: trust exactly one certificate, by fingerprint
        override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) {
            if (chain.isEmpty() || sha256Hex(chain[0].encoded) != pin) throw PinMismatch()
        }

        override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) = throw CertificateException()
        override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
    }

    /** Accepts any certificate. Only used by [fingerprintOf], which sends no data and just reads the certificate. */
    @SuppressLint("CustomX509TrustManager", "TrustAllX509TrustManager")
    private object ReadOnlyTrust : X509TrustManager {
        override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) = Unit
        override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) = Unit
        override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
    }

    private inline fun <reified T : Throwable> Throwable.hasCause(): Boolean {
        var t: Throwable? = this
        while (t != null) {
            if (t is T) return true
            t = t.cause
        }
        return false
    }

    private fun hostPart(host: String) = if (':' in host && !host.startsWith("[")) "[$host]" else host

    private companion object {
        fun sha256Hex(bytes: ByteArray): String =
            MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
    }
}

private const val MAX_FRAME_BYTES = 16 * 1024 * 1024
private const val BIG_TEST_KB = 3072
