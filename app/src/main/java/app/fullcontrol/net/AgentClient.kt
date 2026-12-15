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
            val json = JSONObject(reply.body)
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

    private class Reply(val code: Int, val body: String)

    /** One authenticated, pinned HTTPS request. A 401 becomes [AgentError.Unauthorized]; other codes are returned. */
    private fun call(pc: Pc, method: String, path: String): Reply {
        val context = SSLContext.getInstance("TLS").apply { init(null, arrayOf(PinnedTrust(pc.fingerprint)), null) }
        val connection = URL("https://${hostPart(pc.host)}:${pc.port}$path").openConnection() as HttpsURLConnection
        connection.sslSocketFactory = context.socketFactory
        // Safe to accept any name: the certificate itself is pinned, which is stricter than a name check.
        connection.hostnameVerifier = HostnameVerifier { _, _ -> true }
        connection.connectTimeout = timeoutMs
        connection.readTimeout = timeoutMs
        connection.requestMethod = method
        connection.setRequestProperty("Authorization", "Bearer ${pc.token}")
        try {
            val code = connection.responseCode
            if (code == 401) throw AgentError.Unauthorized()
            val stream = if (code in 200..299) connection.inputStream else connection.errorStream
            return Reply(code, stream?.bufferedReader()?.use { it.readText() }.orEmpty())
        } catch (e: SSLException) {
            throw if (e.hasCause<PinMismatch>()) AgentError.CertMismatch() else AgentError.Unreachable(e)
        } catch (e: IOException) {
            throw AgentError.Unreachable(e)
        } finally {
            connection.disconnect()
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
