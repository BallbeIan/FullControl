package app.fullcontrol.net

import app.fullcontrol.data.Pc
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Assume.assumeNotNull
import org.junit.Before
import org.junit.Test
import java.io.File
import java.net.ServerSocket
import java.nio.file.Files

/**
 * Runs the real agent and talks to it with [AgentClient]. Needs a Linux build of the agent; point FC_AGENT_BIN at it:
 *   (cd agent && go build -o /tmp/fc-agent .) && FC_AGENT_BIN=/tmp/fc-agent ./gradlew testDebugUnitTest
 * Skipped when FC_AGENT_BIN is not set.
 */
class AgentClientTest {
    private var process: Process? = null
    private var port = 0
    private lateinit var token: String
    private lateinit var fingerprint: String
    private val client = AgentClient(timeoutMs = 3000)
    private val agentLog = java.util.concurrent.CopyOnWriteArrayList<String>()

    @Before
    fun startAgent() {
        val bin = System.getenv("FC_AGENT_BIN")
        assumeNotNull(bin)
        port = ServerSocket(0).use { it.localPort }
        val config = Files.createTempDirectory("fc-agent").toFile()
        val p = ProcessBuilder(bin, "-port", port.toString(), "-config", config.path, "-dry-run").redirectErrorStream(true).start()
        process = p
        val reader = p.inputStream.bufferedReader()
        while (true) {
            val line = reader.readLine() ?: error("agent exited before printing its fingerprint")
            if (line.startsWith("Token: ")) token = line.removePrefix("Token: ").trim()
            if (line.startsWith("Certificate SHA-256: ")) {
                fingerprint = line.removePrefix("Certificate SHA-256: ").trim()
                break
            }
        }
        // Keep collecting the agent's output: the power tests look for its "power: ..." log lines.
        Thread {
            reader.forEachLine { agentLog += it }
        }.apply { isDaemon = true }.start()
        Thread.sleep(300) // let the listener come up
    }

    @After
    fun stopAgent() {
        process?.destroy()
    }

    private fun pc(token: String = this.token, fingerprint: String = this.fingerprint, port: Int = this.port) =
        Pc("id", "test", "localhost", port, token, fingerprint)

    @Test
    fun fingerprintMatchesWhatTheAgentPrinted() {
        assertEquals(fingerprint, client.fingerprintOf("localhost", port))
    }

    @Test
    fun infoWorksWithTokenAndPinnedFingerprint() {
        val info = client.info(pc())
        assertEquals("linux", info.os)
        assertTrue(info.name.isNotBlank())
        assertTrue(info.agentVersion.isNotBlank())
        assertTrue("power" in info.capabilities)
    }

    @Test
    fun wrongTokenIsUnauthorized() {
        try {
            client.info(pc(token = "wrong"))
            fail("expected Unauthorized")
        } catch (e: AgentError.Unauthorized) {
        }
    }

    @Test
    fun wrongFingerprintIsCertMismatch() {
        try {
            client.info(pc(fingerprint = "0".repeat(64)))
            fail("expected CertMismatch")
        } catch (e: AgentError.CertMismatch) {
        }
    }

    @Test
    fun closedPortIsUnreachable() {
        val closed = ServerSocket(0).use { it.localPort }
        try {
            client.info(pc(port = closed))
            fail("expected Unreachable")
        } catch (e: AgentError.Unreachable) {
        }
        try {
            client.fingerprintOf("localhost", closed)
            fail("expected Unreachable")
        } catch (e: AgentError.Unreachable) {
        }
    }

    private fun waitForLog(text: String): Boolean {
        repeat(40) {
            if (agentLog.any { it.contains(text) }) return true
            Thread.sleep(100)
        }
        return false
    }

    @Test
    fun everyPowerActionIsAcceptedAndPerformed() {
        for (action in listOf("lock", "sleep", "restart", "shutdown")) {
            client.power(pc(), action)
            assertTrue("agent never performed $action", waitForLog("power: $action (dry run"))
        }
    }

    @Test
    fun powerWithWrongTokenIsUnauthorizedAndDoesNothing() {
        try {
            client.power(pc(token = "wrong"), "shutdown")
            fail("expected Unauthorized")
        } catch (e: AgentError.Unauthorized) {
        }
        Thread.sleep(1200) // longer than the agent's delay before acting
        assertTrue(agentLog.none { it.contains("power: shutdown") })
    }

    @Test
    fun unknownPowerActionIsRefused() {
        try {
            client.power(pc(), "format-disk")
            fail("expected an error")
        } catch (e: AgentError.Other) {
            assertTrue(e.message!!.contains("doesn't know"))
        }
    }
}
