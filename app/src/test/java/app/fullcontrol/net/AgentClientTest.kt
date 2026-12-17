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
 * Runs the real (Windows) agent in -dry-run mode and talks to it with [AgentClient]. Point FC_AGENT_BIN at the built
 * .exe; skipped when it is not set (e.g. on Linux). CI runs it on a Windows machine, see build.yml.
 */
class AgentClientTest {
    private var process: Process? = null
    private var port = 0
    private lateinit var token: String
    private lateinit var fingerprint: String
    private val client = AgentClient(timeoutMs = 3000)
    private lateinit var qrPng: File
    private val agentLog = java.util.concurrent.CopyOnWriteArrayList<String>()

    @Before
    fun startAgent() {
        val bin = System.getenv("FC_AGENT_BIN")
        // On CI a missing agent is a failure, not a quiet skip.
        if (System.getenv("CI") != null) org.junit.Assert.assertNotNull("FC_AGENT_BIN must be set on CI", bin)
        assumeNotNull(bin)
        port = ServerSocket(0).use { it.localPort }
        val config = Files.createTempDirectory("fc-agent").toFile()
        qrPng = File(config, "pairing.png")
        val p = ProcessBuilder(bin, "-port", port.toString(), "-config", config.path, "-dry-run", "-pairing-png", qrPng.path).redirectErrorStream(true).start()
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

    /** Reads a QR code from a PNG, the way the phone's scanner would from the camera. */
    private fun decodeQr(file: File): String {
        // javax.imageio is in the JDK running the tests but not in the Android API the code compiles against: use reflection.
        val image = Class.forName("javax.imageio.ImageIO").getMethod("read", File::class.java).invoke(null, file)!!
        val cls = image.javaClass
        val width = cls.getMethod("getWidth").invoke(image) as Int
        val height = cls.getMethod("getHeight").invoke(image) as Int
        val pixels = IntArray(width * height)
        cls.getMethod("getRGB", Int::class.java, Int::class.java, Int::class.java, Int::class.java, IntArray::class.java, Int::class.java, Int::class.java)
            .invoke(image, 0, 0, width, height, pixels, 0, width)
        val bitmap = com.google.zxing.BinaryBitmap(
            com.google.zxing.common.HybridBinarizer(com.google.zxing.RGBLuminanceSource(width, height, pixels)),
        )
        return com.google.zxing.qrcode.QRCodeReader().decode(bitmap).text
    }

    @Test
    fun theQrCodeTheAgentMakesPairsThePhone() {
        val link = app.fullcontrol.data.PairingLink.parse(decodeQr(qrPng))
        org.junit.Assert.assertNotNull("QR code did not decode into a pairing link", link)
        link!!
        assertEquals(token, link.token)
        assertEquals(fingerprint, link.fingerprint)
        assertEquals(port, link.port)
        assertTrue("the QR code lists no addresses", link.hosts.isNotEmpty())
        // What the phone does next, over loopback (the listed LAN addresses may be firewalled on a CI machine).
        val info = client.info(Pc("id", "x", "localhost", link.port, link.token, link.fingerprint))
        assertTrue(info.name.isNotBlank())
    }

    @Test
    fun theLiveScreenStreamDeliversManyPictures() {
        val stream = client.openScreenStream(pc(), width = 640)
        try {
            val started = System.nanoTime()
            var count = 0
            var tilePackets = 0
            while (System.nanoTime() - started < 2_000_000_000L) {
                val received = stream.next() ?: break
                val message = if (FrameProtocol.isStamped(received)) received.copyOfRange(8, received.size) else received
                if (count == 0) {
                    assertTrue("the first message must be a whole JPEG", message.size > 100 && message[0] == 0xFF.toByte() && message[1] == 0xD8.toByte())
                } else if (FrameProtocol.isTilePacket(message)) {
                    assertTrue("a damaged tile packet", FrameProtocol.parse(message) != null)
                    tilePackets++
                } else {
                    assertTrue("neither a JPEG nor a tile packet", message.size > 100 && message[0] == 0xFF.toByte() && message[1] == 0xD8.toByte())
                }
                count++
            }
            // The test pattern only changes a stripe at a time, so most messages should be partial pictures.
            assertTrue("no tile packets arrived ($count messages)", tilePackets > 0)
            // one picture per request manages a handful a second; the stream should be several times better. (This also proves
            // the acknowledgements flow: the agent keeps only 3 pictures in flight, so without them it would stall after 3.)
            assertTrue("only $count pictures in 2 seconds", count >= 12)
        } finally {
            stream.close()
        }
    }

    @Test
    fun theClipboardGoesBothWays() {
        val text = "héllo from the phone 🙂\nsecond line"
        client.setClipboard(pc(), text)
        val back = client.getClipboard(pc())
        assertEquals(text, back.text)
        assertTrue(!back.truncated)
    }

    @Test
    fun theLinkTestMeasuresTheNetwork() {
        val result = client.linkTest(pc(), kilobytes = 128)
        assertEquals(128, result.downloadKilobytes)
        assertTrue(result.megabitsPerSecond > 0.5) // loopback: far faster than this
    }

    @Test
    fun theStreamNeedsTheToken() {
        try {
            client.openScreenStream(pc(token = "wrong"), width = 640)
            fail("expected Unauthorized")
        } catch (e: AgentError.Unauthorized) {
            // expected
        }
    }

    @Test
    fun theQuickKeysAreAccepted() {
        val shortcuts = listOf("c" to listOf("ctrl"), "v" to listOf("ctrl"), "tab" to listOf("alt"), "r" to listOf("win"), "win" to emptyList())
        for ((key, modifiers) in shortcuts) {
            client.input(pc(), org.json.JSONObject().put("type", "key").put("key", key).put("modifiers", org.json.JSONArray(modifiers)))
        }
    }

    @Test
    fun typingWithBackspacesIsAccepted() {
        client.input(pc(), org.json.JSONObject().put("type", "text").put("text", "hello\b\bp"))
    }

    @Test
    fun fingerprintMatchesWhatTheAgentPrinted() {
        assertEquals(fingerprint, client.fingerprintOf("localhost", port))
    }

    @Test
    fun infoWorksWithTokenAndPinnedFingerprint() {
        val info = client.info(pc())
        assertEquals("windows", info.os)
        assertTrue(info.name.isNotBlank())
        assertTrue(info.agentVersion.isNotBlank())
        assertTrue(info.capabilities.containsAll(listOf("power", "commands", "screen")))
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

    @Test
    fun commandsAreSentAndAnswered() {
        val reply = client.run(pc(), "echo hello")
        assertEquals(0, reply.exitCode)
        assertTrue(reply.output, reply.output.contains("[dry run] not run (cmd): echo hello"))
        val ps = client.run(pc(), "Get-Date", shell = "powershell")
        assertTrue(ps.output, ps.output.contains("[dry run] not run (powershell): Get-Date"))
    }

    @Test
    fun screenIsAJpegOfTheRequestedWidth() {
        val bytes = client.screen(pc(), 640)
        assertTrue("too small to be a picture: ${bytes.size} bytes", bytes.size > 1000)
        assertEquals(0xFF.toByte(), bytes[0])
        assertEquals(0xD8.toByte(), bytes[1]) // JPEG start marker
    }

    @Test
    fun inputIsAcceptedOrRefused() {
        client.input(pc(), org.json.JSONObject().put("type", "click").put("x", 0.5).put("y", 0.25).put("button", "right"))
        assertTrue("agent never saw the click", waitForLog("input: click right at 0.50,0.25"))
        try {
            client.input(pc(), org.json.JSONObject().put("type", "click").put("x", 2.0).put("y", 0.0))
            fail("expected a refusal")
        } catch (e: AgentError.Other) {
            assertTrue(e.message!!.contains("between 0 and 1"))
        }
    }

    @Test
    fun commandsNeedTheTokenToo() {
        try {
            client.run(pc(token = "wrong"), "echo hi")
            fail("expected Unauthorized")
        } catch (e: AgentError.Unauthorized) {
        }
    }
}
