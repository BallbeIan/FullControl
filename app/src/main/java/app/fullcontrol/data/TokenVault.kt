package app.fullcontrol.data

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Encrypts the PC tokens with a key that lives in the Android Keystore (it never leaves the secure hardware or system service, and is
 * not part of the app's files), so a copy of the app's storage on its own does not reveal the tokens, which give full control of a PC.
 * Stored form: "v1:" + base64(iv) + ":" + base64(ciphertext). Anything else is treated as an old, unencrypted token and is
 * re-saved encrypted the next time the list is saved.
 */
object TokenVault {
    private const val ALIAS = "fullcontrol-tokens"
    private const val PREFIX = "v1:"

    private fun key(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (store.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        generator.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
        return generator.generateKey()
    }

    /** The token ready to store. If the Keystore cannot be used (it should always work on a real phone) the token is kept as it was. */
    fun seal(token: String): String = try {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, key()) }
        PREFIX + Base64.encodeToString(cipher.iv, Base64.NO_WRAP) + ":" + Base64.encodeToString(cipher.doFinal(token.toByteArray()), Base64.NO_WRAP)
    } catch (e: Exception) {
        token
    }

    /** The token, or null if it was encrypted and cannot be decrypted (the key was lost): the PC then has to be added again. */
    fun open(stored: String): String? {
        if (!stored.startsWith(PREFIX)) return stored
        return try {
            val (iv, data) = stored.removePrefix(PREFIX).split(':').map { Base64.decode(it, Base64.NO_WRAP) }
            val cipher = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, iv)) }
            String(cipher.doFinal(data))
        } catch (e: Exception) {
            null
        }
    }
}
