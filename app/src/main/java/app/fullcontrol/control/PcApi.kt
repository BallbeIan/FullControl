package app.fullcontrol.control

import app.fullcontrol.data.Pc
import app.fullcontrol.net.AgentClient
import app.fullcontrol.net.AgentError
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

enum class PowerAction(val label: String, val doing: String) {
    Lock("Lock", "Locking"),
    Sleep("Sleep", "Putting to sleep"),
    Restart("Restart", "Restarting"),
    Shutdown("Shut down", "Shutting down"),
}

enum class MediaKey { PlayPause, Next, Previous, Mute }

data class MediaState(
    val title: String?,
    val artist: String?,
    val playing: Boolean,
    val volume: Int,
    val muted: Boolean,
)

data class CommandResult(val output: String, val exitCode: Int)

/** The groups of things a PC can be asked to do. An agent lists the ones it supports in `/info`. */
enum class Feature(val id: String) { Power("power"), Media("media"), Commands("commands"), Screen("screen") }

/**
 * Everything the app can ask a PC to do. [DemoPcApi] answers for demo PCs; real PCs will get an implementation that
 * talks to the agent once the agent supports these actions (until then [UnsupportedApi]).
 */
interface PcApi {
    /** False for the features this PC's agent can't do (yet); the screens then switch those controls off. */
    fun supports(feature: Feature): Boolean

    suspend fun power(action: PowerAction)
    suspend fun media(): MediaState
    suspend fun mediaKey(key: MediaKey): MediaState
    suspend fun setVolume(percent: Int): MediaState
    suspend fun run(command: String): CommandResult
}

/** A real PC through its agent. Only what the agent listed in [capabilities] is supported. */
class AgentPcApi(private val client: AgentClient, private val pc: Pc, private val capabilities: Set<String>) : PcApi {
    override fun supports(feature: Feature) = feature.id in capabilities

    override suspend fun power(action: PowerAction) {
        if (!supports(Feature.Power)) throw AgentError.Other("This PC's agent can't do that yet.")
        withContext(Dispatchers.IO) { client.power(pc, action.name.lowercase()) }
    }

    private fun nope(): Nothing = throw AgentError.Other("This PC's agent can't do that yet.")
    override suspend fun media() = nope()
    override suspend fun mediaKey(key: MediaKey) = nope()
    override suspend fun setVolume(percent: Int) = nope()
    override suspend fun run(command: String) = nope()
}

/** Used when nothing is known about the PC (e.g. it is offline): nothing is supported. */
object UnsupportedApi : PcApi {
    override fun supports(feature: Feature) = false
    private fun nope(): Nothing = throw AgentError.Other("This PC's agent can't do that yet.")
    override suspend fun power(action: PowerAction) = nope()
    override suspend fun media() = nope()
    override suspend fun mediaKey(key: MediaKey) = nope()
    override suspend fun setVolume(percent: Int) = nope()
    override suspend fun run(command: String) = nope()
}
