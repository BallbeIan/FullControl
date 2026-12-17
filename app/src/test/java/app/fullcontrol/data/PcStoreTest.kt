package app.fullcontrol.data

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
@org.robolectric.annotation.Config(sdk = [34])
class PcStoreTest {
    private val context: Context = ApplicationProvider.getApplicationContext()
    private val prefs = context.getSharedPreferences("pcs", Context.MODE_PRIVATE)

    private fun stored(token: String) = JSONArray().put(
        JSONObject().put("id", "1").put("name", "Desk").put("host", "10.0.0.2").put("port", 8443)
            .put("token", token).put("fingerprint", "f".repeat(64)),
    ).toString()

    private fun storedToken() = JSONArray(prefs.getString("list", "[]")).getJSONObject(0).getString("token")

    @Test
    fun aTokenThatCannotBeDecryptedIsKeptNotDropped() {
        val broken = "v1:AAAA:BBBB" // what a Keystore that failed to decrypt would leave behind
        prefs.edit().putString("list", stored(broken)).commit()
        val store = PcStore(context)
        val pcs = store.load()
        assertEquals(1, pcs.size) // still listed, so the person can see it needs pairing again
        assertEquals("", pcs[0].token)
        store.save(pcs.map { it.copy(name = "Renamed") }) // any later save (a rename, a new address...)
        assertEquals(broken, storedToken()) // must not have destroyed the stored token
    }

    @Test
    fun aNewTokenReplacesAnUndecryptableOne() {
        prefs.edit().putString("list", stored("v1:AAAA:BBBB")).commit()
        val store = PcStore(context)
        val fresh = store.load().map { it.copy(token = "a".repeat(64)) }
        store.save(fresh)
        assertEquals("a".repeat(64), PcStore(context).load()[0].token)
    }

    @Test
    fun anOldPlaintextTokenIsReadAndEncryptedStraightAway() {
        val token = "c".repeat(64)
        prefs.edit().putString("list", stored(token)).commit()
        assertEquals(token, PcStore(context).load()[0].token)
        // Robolectric has no Android Keystore, so it stays as it was there; on a phone it is now "v1:..." (see TokenVault)
        assertTrue(storedToken() == token || storedToken().startsWith("v1:"))
    }
}

class RelayLinkTest {
    private val token = "a".repeat(64)
    private val fp = "b".repeat(64)

    @org.junit.Test
    fun aRelayCodeIsOnlyAcceptedAsARelayCode() {
        val code = "FW1/${token.uppercase()}/${fp.uppercase()}/9443/100.64.0.5/PVE"
        val link = PairingLink.parse(code, "FW1")!!
        assertEquals(listOf("100.64.0.5", "pve"), link.hosts)
        assertEquals(9443, link.port)
        assertEquals(token, link.token)
        org.junit.Assert.assertNull(PairingLink.parse(code)) // a PC's scanner refuses it
        org.junit.Assert.assertNull(PairingLink.parse(code.replace("FW1", "FC1"), "FW1")) // and the relay's refuses a PC's
    }
}
