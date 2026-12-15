package app.fullcontrol.control

import app.fullcontrol.net.AgentError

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

/**
 * Everything the app can ask a PC to do. [DemoPcApi] answers for demo PCs; real PCs will get an implementation that
 * talks to the agent once the agent supports these actions (until then [UnsupportedApi]).
 */
interface PcApi {
    /** False when the PC's agent can't do any of this yet; the screens then disable the controls. */
    val supported: Boolean

    suspend fun power(action: PowerAction)
    suspend fun media(): MediaState
    suspend fun mediaKey(key: MediaKey): MediaState
    suspend fun setVolume(percent: Int): MediaState
    suspend fun run(command: String): CommandResult
}

object UnsupportedApi : PcApi {
    override val supported = false
    private fun nope(): Nothing = throw AgentError.Other("This PC's agent can't do that yet.")
    override suspend fun power(action: PowerAction) = nope()
    override suspend fun media() = nope()
    override suspend fun mediaKey(key: MediaKey) = nope()
    override suspend fun setVolume(percent: Int) = nope()
    override suspend fun run(command: String) = nope()
}
