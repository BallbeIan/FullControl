package app.fullcontrol.data

import android.content.Context
import org.json.JSONObject

/**
 * The wake relay: a small program on an always-on machine at home (see relay/) that sends Wake-on-LAN packets for the phone when the
 * phone is away (on a VPN). Kept as a [Pc] so the same pinned, authenticated connection code is used; the token is encrypted like the
 * PCs' tokens. A relay whose token cannot be decrypted shows up with an empty token and is only replaced when it is paired again.
 */
class RelayStore(context: Context) {
    private val prefs = context.getSharedPreferences("relay", Context.MODE_PRIVATE)

    fun load(): Pc? {
        val raw = prefs.getString("relay", null) ?: return null
        return runCatching {
            val o = JSONObject(raw)
            Pc(
                id = "relay", name = "Wake relay", host = o.getString("host"), port = o.getInt("port"),
                token = TokenVault.open(o.getString("token")) ?: "", fingerprint = o.getString("fingerprint"),
                knownHosts = o.optJSONArray("hosts")?.let { a -> (0 until a.length()).map { a.getString(it) } } ?: emptyList(),
            )
        }.getOrNull()
    }

    fun save(relay: Pc?) {
        if (relay == null) {
            prefs.edit().remove("relay").apply()
            return
        }
        val o = JSONObject().put("host", relay.host).put("port", relay.port).put("token", TokenVault.seal(relay.token))
            .put("fingerprint", relay.fingerprint).put("hosts", org.json.JSONArray(relay.knownHosts))
        prefs.edit().putString("relay", o.toString()).apply()
    }
}
