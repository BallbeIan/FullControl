package app.fullcontrol.data

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject

/** A saved command with a friendly name. Shortcuts are shared by all PCs. */
data class Shortcut(val name: String, val command: String)

class ShortcutStore(context: Context) {
    private val prefs = context.getSharedPreferences("shortcuts", Context.MODE_PRIVATE)

    fun load(): List<Shortcut> {
        val raw = prefs.getString(KEY, null) ?: return DEFAULTS
        return runCatching {
            val array = JSONArray(raw)
            List(array.length()) { i -> array.getJSONObject(i).let { Shortcut(it.getString("name"), it.getString("command")) } }
        }.getOrDefault(DEFAULTS)
    }

    fun save(list: List<Shortcut>) {
        val array = JSONArray()
        list.forEach { array.put(JSONObject().put("name", it.name).put("command", it.command)) }
        prefs.edit().putString(KEY, array.toString()).apply()
    }

    private companion object {
        const val KEY = "list"
        val DEFAULTS = listOf(
            Shortcut("Show IP address", "ipconfig"),
            Shortcut("Running programs", "tasklist"),
            Shortcut("Who is logged in", "whoami"),
        )
    }
}
