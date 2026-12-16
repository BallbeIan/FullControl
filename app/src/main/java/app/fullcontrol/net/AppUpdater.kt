package app.fullcontrol.net

import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

/**
 * Looks for a newer version of this app in the project's GitHub releases and downloads it.
 *
 * `<releases>/latest` redirects to the newest release that is not a pre-release, so reading where it points gives the
 * newest version without any API. The APK and its `.sha256` come from that release; a download that does not match its
 * checksum is deleted. Android itself refuses to install an update that is not signed with the same key as the installed
 * app, and asks the person before installing anything.
 */
class AppUpdater(private val releases: String = DEFAULT_RELEASES) {
    class Release(val tag: String) {
        val version: String get() = tag.removePrefix("v")
        val apkName: String get() = "FullControl-$version.apk"
    }

    class UpdateException(message: String, cause: Throwable? = null) : Exception(message, cause)

    /** The newest release, or an [UpdateException] saying why it could not be found out. */
    fun latest(): Release {
        val connection = (URL("$releases/latest").openConnection() as HttpURLConnection)
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 15_000
            connection.readTimeout = 15_000
            connection.setRequestProperty("User-Agent", "FullControl-app")
            val code = connection.responseCode
            val location = connection.getHeaderField("Location")
            if (code !in 300..399 || location == null) throw UpdateException("GitHub did not name a latest release (answer $code).")
            val tag = location.substringBefore('?').trimEnd('/').substringAfterLast('/')
            if (!TAG.matches(tag)) throw UpdateException("The latest release \"$tag\" does not have a normal version number.")
            return Release(tag)
        } catch (e: IOException) {
            throw UpdateException("Could not reach GitHub to look for updates.", e)
        } finally {
            connection.disconnect()
        }
    }

    /** Downloads the release's APK into [dir] and returns it, but only if it matches its published checksum. */
    fun download(release: Release, dir: File): File {
        val wanted = parseChecksum(String(fetch("$releases/download/${release.tag}/${release.apkName}.sha256", 4096)), release.apkName)
            ?: throw UpdateException("The checksum file of this release is not in the expected format.")
        dir.mkdirs()
        dir.listFiles()?.forEach { it.delete() } // only the newest download is kept
        val target = File(dir, release.apkName)
        val digest = MessageDigest.getInstance("SHA-256")
        val connection = URL("$releases/download/${release.tag}/${release.apkName}").openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 15_000
            connection.readTimeout = 60_000
            connection.setRequestProperty("User-Agent", "FullControl-app")
            if (connection.responseCode != 200) throw UpdateException("The download answered ${connection.responseCode}.")
            var total = 0L
            connection.inputStream.use { input ->
                target.outputStream().use { out -> // straight to the file, so a big download never has to fit in memory
                    val buffer = ByteArray(64 * 1024)
                    while (true) {
                        val n = input.read(buffer)
                        if (n < 0) break
                        total += n
                        if (total > MAX_APK_BYTES) throw UpdateException("The download is bigger than the ${MAX_APK_BYTES shr 20} MB allowed.")
                        digest.update(buffer, 0, n)
                        out.write(buffer, 0, n)
                    }
                }
            }
        } catch (e: IOException) {
            target.delete()
            throw UpdateException("The download failed: ${e.message}", e)
        } catch (e: UpdateException) {
            target.delete()
            throw e
        } finally {
            connection.disconnect()
        }
        val got = digest.digest().joinToString("") { "%02x".format(it) }
        if (got != wanted) {
            target.delete()
            throw UpdateException("The download does not match its published checksum, so it was not used.")
        }
        return target
    }

    private fun fetch(url: String, limit: Int): ByteArray {
        val connection = URL(url).openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 15_000
            connection.readTimeout = 60_000
            connection.setRequestProperty("User-Agent", "FullControl-app")
            if (connection.responseCode != 200) throw UpdateException("$url answered ${connection.responseCode}.")
            val out = java.io.ByteArrayOutputStream()
            connection.inputStream.use { input ->
                val buffer = ByteArray(64 * 1024)
                while (true) {
                    val n = input.read(buffer)
                    if (n < 0) break
                    out.write(buffer, 0, n)
                    if (out.size() > limit) throw UpdateException("The download is bigger than the ${limit shr 20} MB allowed.")
                }
            }
            return out.toByteArray()
        } catch (e: IOException) {
            throw UpdateException("The download failed: ${e.message}", e)
        } finally {
            connection.disconnect()
        }
    }

    companion object {
        const val DEFAULT_RELEASES = "https://github.com/BallbeIan/FullControl/releases"
        private const val MAX_APK_BYTES = 100 * 1024 * 1024
        private val TAG = Regex("""v\d+(\.\d+)*""")

        private fun parts(v: String): List<Int> =
            v.trim().removePrefix("v").split('.').map { it.toIntOrNull() ?: return listOf(0) }

        /** Is version [a] newer than [b]? ("1.10" is newer than "1.9".) */
        fun isNewer(a: String, b: String): Boolean {
            val x = parts(a)
            val y = parts(b)
            for (i in 0 until maxOf(x.size, y.size)) {
                val p = x.getOrElse(i) { 0 }
                val q = y.getOrElse(i) { 0 }
                if (p != q) return p > q
            }
            return false
        }

        /** Reads `<64 hex>  <file name>` as `sha256sum` writes it. */
        fun parseChecksum(text: String, fileName: String): String? {
            for (line in text.lines()) {
                val f = line.trim().split(Regex("\\s+"))
                val sum = f.firstOrNull() ?: continue
                if (sum.length == 64 && sum.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' } &&
                    (f.size == 1 || f[1].removePrefix("*") == fileName)
                ) return sum.lowercase()
            }
            return null
        }
    }
}
