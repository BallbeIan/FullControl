package app.fullcontrol.data

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject

/** Keeps the list of PCs in the app's private storage (not readable by other apps; backups are disabled). */
class PcStore(context: Context) {
    private val prefs = context.getSharedPreferences("pcs", Context.MODE_PRIVATE)

    /**
     * The stored form of tokens that could not be decrypted when the list was loaded. They are kept (and written back as they were),
     * never dropped: the Keystore can fail for a moment (early after boot, say), and saving a list without those PCs would delete
     * them for good. Such a PC shows up with an empty token ("needs pairing again"); scanning its code again replaces it.
     */
    private val undecrypted = HashMap<String, String>()

    fun load(): List<Pc> {
        val raw = prefs.getString(KEY, null) ?: return emptyList()
        var plaintext = false
        val list = runCatching {
            val array = JSONArray(raw)
            (0 until array.length()).map { array.getJSONObject(it) }
                .filterNot { it.optBoolean("demo", false) } // demo PCs from older versions are dropped
                .map { o ->
                if (!o.getString("token").startsWith("v1:")) plaintext = true // from an older version: encrypted below
                Pc(
                    id = o.getString("id"),
                    name = o.getString("name"),
                    host = o.getString("host"),
                    port = o.getInt("port"),
                    token = TokenVault.open(o.getString("token")).also { if (it == null) undecrypted[o.getString("id")] = o.getString("token") } ?: "",
                    fingerprint = o.getString("fingerprint"),
                    knownHosts = o.optJSONArray("knownHosts")?.let { a -> (0 until a.length()).map { a.getString(it) } } ?: emptyList(),
                    macs = o.optJSONArray("macs")?.let { a -> (0 until a.length()).map { a.getString(it) } } ?: emptyList(),
                )
            }
        }.getOrDefault(emptyList())
        if (plaintext) save(list) // tokens saved by older versions are encrypted now, not at some later save
        return list
    }

    fun save(pcs: List<Pc>) {
        val array = JSONArray()
        pcs.forEach {
            array.put(
                JSONObject()
                    .put("id", it.id).put("name", it.name).put("host", it.host)
                    .put("port", it.port).put("token", if (it.token.isEmpty()) undecrypted[it.id] ?: "" else TokenVault.seal(it.token)).put("fingerprint", it.fingerprint)
                    .put("knownHosts", JSONArray(it.knownHosts)).put("macs", JSONArray(it.macs)),
            )
        }
        prefs.edit().putString(KEY, array.toString()).apply()
    }

    private companion object {
        const val KEY = "list"
    }
}
