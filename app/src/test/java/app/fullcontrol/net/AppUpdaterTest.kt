package app.fullcontrol.net

import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.File
import java.net.InetAddress
import java.net.ServerSocket
import java.security.MessageDigest
import kotlin.concurrent.thread

class AppUpdaterTest {
    private var server: ServerSocket? = null

    @After
    fun stop() { server?.close() }

    /** A stand-in for github.com on loopback: /releases/latest redirects to the newest tag, and release files are downloads. */
    private fun fakeGitHub(latest: String, files: Map<String, ByteArray>): AppUpdater {
        val s = ServerSocket(0, 10, InetAddress.getLoopbackAddress())
        server = s
        thread(isDaemon = true) {
            while (!s.isClosed) {
                val socket = try { s.accept() } catch (_: Exception) { break }
                thread(isDaemon = true) {
                    socket.use {
                        val reader = it.getInputStream().bufferedReader()
                        val path = reader.readLine().split(' ')[1]
                        while (reader.readLine().orEmpty().isNotEmpty()) { /* skip the headers */ }
                        val out = it.getOutputStream()
                        if (path == "/releases/latest") {
                            out.write("HTTP/1.1 302 Found\r\nLocation: /releases/tag/$latest\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".toByteArray())
                        } else {
                            val parts = path.removePrefix("/releases/download/").split('/')
                            val data = files[parts.getOrNull(1)]
                            if (data == null || parts[0] != latest) {
                                out.write("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".toByteArray())
                            } else {
                                out.write("HTTP/1.1 200 OK\r\nContent-Length: ${data.size}\r\nConnection: close\r\n\r\n".toByteArray())
                                out.write(data)
                            }
                        }
                        out.flush()
                    }
                }
            }
        }
        return AppUpdater("http://127.0.0.1:${s.localPort}/releases")
    }

    private fun sha(data: ByteArray) = MessageDigest.getInstance("SHA-256").digest(data).joinToString("") { "%02x".format(it) }

    private fun release(version: String, apk: ByteArray, sum: String = sha(apk)) = mapOf(
        "FullControl-$version.apk" to apk,
        "FullControl-$version.apk.sha256" to "$sum  FullControl-$version.apk\n".toByteArray(),
    )

    @Test
    fun versionsAreComparedAsNumbers() {
        assertTrue(AppUpdater.isNewer("1.10", "1.9"))
        assertTrue(AppUpdater.isNewer("v2.0", "1.99"))
        assertTrue(AppUpdater.isNewer("1.4.1", "1.4"))
        assertFalse(AppUpdater.isNewer("1.4", "1.4"))
        assertFalse(AppUpdater.isNewer("1.3", "1.4"))
        assertFalse(AppUpdater.isNewer("1.4", "1.4.0"))
    }

    @Test
    fun findsTheLatestRelease() {
        val r = fakeGitHub("v1.5", emptyMap()).latest()
        assertEquals("v1.5", r.tag)
        assertEquals("1.5", r.version)
        assertEquals("FullControl-1.5.apk", r.apkName)
    }

    @Test
    fun refusesAnOddLookingTag() {
        try {
            fakeGitHub("v1.5-beta", emptyMap()).latest()
            fail("accepted a pre-release tag")
        } catch (_: AppUpdater.UpdateException) {
        }
    }

    @Test
    fun downloadsAndVerifiesTheApk() {
        val apk = ByteArray(5000) { it.toByte() }
        val updater = fakeGitHub("v1.5", release("1.5", apk))
        val dir = File.createTempFile("upd", "").apply { delete() }
        val file = updater.download(updater.latest(), dir)
        assertEquals("FullControl-1.5.apk", file.name)
        assertTrue(file.readBytes().contentEquals(apk))
        dir.deleteRecursively()
    }

    @Test
    fun refusesAnApkThatDoesNotMatchItsChecksum() {
        val updater = fakeGitHub("v1.5", release("1.5", "tampered".toByteArray(), sum = "0".repeat(64)))
        val dir = File.createTempFile("upd", "").apply { delete() }
        try {
            updater.download(updater.latest(), dir)
            fail("installed a file that fails its checksum")
        } catch (e: AppUpdater.UpdateException) {
            assertTrue(e.message!!.contains("checksum"))
        }
        assertTrue(dir.listFiles().isNullOrEmpty())
        dir.deleteRecursively()
    }

    @Test
    fun refusesAMissingChecksum() {
        val updater = fakeGitHub("v1.5", mapOf("FullControl-1.5.apk" to ByteArray(10)))
        try {
            updater.download(updater.latest(), File.createTempFile("upd", "").apply { delete() })
            fail("installed without a checksum")
        } catch (_: AppUpdater.UpdateException) {
        }
    }

    @Test
    fun readsChecksumFiles() {
        val sum = "ab".repeat(32)
        assertEquals(sum, AppUpdater.parseChecksum("$sum  FullControl-1.5.apk\n", "FullControl-1.5.apk"))
        assertEquals(sum, AppUpdater.parseChecksum("$sum *FullControl-1.5.apk", "FullControl-1.5.apk"))
        assertEquals(sum, AppUpdater.parseChecksum(sum.uppercase(), "FullControl-1.5.apk"))
        assertNull(AppUpdater.parseChecksum("$sum  other.apk", "FullControl-1.5.apk"))
        assertNull(AppUpdater.parseChecksum("not a checksum", "FullControl-1.5.apk"))
    }
}
