package app.fullcontrol.net

import android.content.pm.PackageManager
import java.io.File
import java.security.MessageDigest

/** Checks that a downloaded APK is signed by the same key as the app that is installed, before the installer is even offered. */
object ApkSigner {
    private fun hashes(signers: Array<android.content.pm.Signature>?): Set<String> =
        signers.orEmpty().map { MessageDigest.getInstance("SHA-256").digest(it.toByteArray()).joinToString("") { b -> "%02x".format(b) } }.toSet()

    fun sameSigner(pm: PackageManager, packageName: String, apk: File): Boolean {
        val flags = PackageManager.GET_SIGNING_CERTIFICATES
        val installed = runCatching { pm.getPackageInfo(packageName, flags).signingInfo?.apkContentsSigners }.getOrNull()
        val downloaded = runCatching { pm.getPackageArchiveInfo(apk.path, flags)?.signingInfo?.apkContentsSigners }.getOrNull()
        val a = hashes(installed)
        return a.isNotEmpty() && a == hashes(downloaded)
    }
}
