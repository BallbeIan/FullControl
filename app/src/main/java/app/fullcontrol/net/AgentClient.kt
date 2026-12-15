package app.fullcontrol.net

import android.annotation.SuppressLint
import app.fullcontrol.data.Pc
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
)

/** Why talking to an agent failed. */
sealed class AgentError(message: String, cause: Throwable? = null) : Exception(message, cause) {
    /** Nothing answered: wrong address, PC off, agent not running, or no network. */
    class Unreachable(cause: Throwable? = null) : AgentError("Could not reach the PC", cause)

    /** The agent answered but rejected the token. */
    class Unauthorized : AgentError("The token was rejected")

    /** The certificate is not the one that was confirmed when the PC was added. */
    class CertMismatch : AgentError("The PC's certificate has changed")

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

    /** `POST /run`: runs a command on the PC with cmd.exe and returns what it printed. */
    fun run(pc: Pc, command: String, timeoutSeconds: Int = 30): RunReply {
        val body = JSONObject().put("command", command).put("timeoutSeconds", timeoutSeconds).toString()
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

    private class Reply(val code: Int, val bytes: ByteArray) {
        val text: String get() = String(bytes, Charsets.UTF_8)
    }

    // One TLS setup per pinned fingerprint, so connections can be reused between requests (important for live screen
    // view, which asks for many pictures a second).
    private val factories = java.util.concurrent.ConcurrentHashMap<String, javax.net.ssl.SSLSocketFactory>()

    private fun factoryFor(fingerprint: String) = factories.getOrPut(fingerprint.lowercase()) {
        SSLContext.getInstance("TLS").apply { init(null, arrayOf(PinnedTrust(fingerprint)), null) }.socketFactory
    }

    /** One authenticated, pinned HTTPS request. A 401 becomes [AgentError.Unauthorized]; other codes are returned. */
    private fun call(pc: Pc, method: String, path: String, body: String? = null, readTimeoutMs: Int = timeoutMs): Reply {
        val connection = URL("https://${hostPart(pc.host)}:${pc.port}$path").openConnection() as HttpsURLConnection
        connection.sslSocketFactory = factoryFor(pc.fingerprint)
        // Safe to accept any name: the certificate itself is pinned, which is stricter than a name check.
        connection.hostnameVerifier = HostnameVerifier { _, _ -> true }
        connection.connectTimeout = timeoutMs
        connection.readTimeout = readTimeoutMs
        connection.requestMethod = method
        connection.setRequestProperty("Authorization", "Bearer ${pc.token}")
        if (body != null) {
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json")
            connection.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
        }
        try {
            val code = connection.responseCode
            if (code == 401) throw AgentError.Unauthorized()
            val stream = if (code in 200..299) connection.inputStream else connection.errorStream
            return Reply(code, stream?.use { it.readBytes() } ?: ByteArray(0))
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
