package app.fullcontrol.data

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject

/** Keeps the list of PCs in the app's private storage (not readable by other apps; backups are disabled). */
class PcStore(context: Context) {
    private val prefs = context.getSharedPreferences("pcs", Context.MODE_PRIVATE)

    fun load(): List<Pc> {
        val raw = prefs.getString(KEY, null) ?: return emptyList()
        return runCatching {
            val array = JSONArray(raw)
            (0 until array.length()).map { array.getJSONObject(it) }
                .filterNot { it.optBoolean("demo", false) } // demo PCs from older versions are dropped
                .filter { TokenVault.open(it.getString("token")) != null } // a token that can't be decrypted: the PC must be added again
                .map { o ->
                Pc(
                    id = o.getString("id"),
                    name = o.getString("name"),
                    host = o.getString("host"),
                    port = o.getInt("port"),
                    token = TokenVault.open(o.getString("token"))!!,
                    fingerprint = o.getString("fingerprint"),
                    knownHosts = o.optJSONArray("knownHosts")?.let { a -> (0 until a.length()).map { a.getString(it) } } ?: emptyList(),
                    macs = o.optJSONArray("macs")?.let { a -> (0 until a.length()).map { a.getString(it) } } ?: emptyList(),
                )
            }
        }.getOrDefault(emptyList())
    }

    fun save(pcs: List<Pc>) {
        val array = JSONArray()
        pcs.forEach {
            array.put(
                JSONObject()
                    .put("id", it.id).put("name", it.name).put("host", it.host)
                    .put("port", it.port).put("token", TokenVault.seal(it.token)).put("fingerprint", it.fingerprint)
                    .put("knownHosts", JSONArray(it.knownHosts)).put("macs", JSONArray(it.macs)),
            )
        }
        prefs.edit().putString(KEY, array.toString()).apply()
    }

    private companion object {
        const val KEY = "list"
    }
}
