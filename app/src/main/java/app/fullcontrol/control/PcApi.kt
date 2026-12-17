package app.fullcontrol.control

import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.launch
import app.fullcontrol.data.Pc
import app.fullcontrol.net.AgentClient
import app.fullcontrol.net.AgentError
import org.json.JSONArray
import org.json.JSONObject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

enum class PowerAction(val label: String, val doing: String) {
    Lock("Lock", "Locking"),
    Sleep("Sleep", "Putting to sleep"),
    Restart("Restart", "Restarting"),
    Shutdown("Shut down", "Shutting down"),
}

data class CommandResult(val output: String, val exitCode: Int)

/** One thing done to the PC's screen. Positions are fractions (0 to 1) of the screen, so resolution doesn't matter. */
sealed interface InputEvent {
    data class Click(val x: Float, val y: Float, val button: String = "left", val double: Boolean = false) : InputEvent

    /** A mouse button goes down, the pointer moves, the button comes up again: that is dragging (a window, a selection). */
    data class Down(val x: Float, val y: Float, val button: String = "left") : InputEvent
    data class Move(val x: Float, val y: Float) : InputEvent
    data class Up(val x: Float, val y: Float, val button: String = "left") : InputEvent

    /** Positive [dy] scrolls down. */
    data class Scroll(val dy: Int) : InputEvent
    data class Text(val text: String) : InputEvent
    data class Key(val key: String, val modifiers: List<String> = emptyList()) : InputEvent
}

/** The groups of things a PC can be asked to do. An agent lists the ones it supports in `/info`. */
enum class Feature(val id: String) { Power("power"), Commands("commands"), Screen("screen"), PowerShell("powershell"), Clipboard("clipboard") }

/**
 * Everything the app can ask a PC to do. [AgentPcApi] talks to the PC's agent for what it reports it can do;
 * [UnsupportedApi] is the fallback while the PC is offline.
 */
interface PcApi {
    /** False for the features this PC's agent can't do (yet); the screens then switch those controls off. */
    fun supports(feature: Feature): Boolean

    suspend fun power(action: PowerAction)
    suspend fun run(command: String, powershell: Boolean = false): CommandResult

    /** One JPEG picture of the PC's screen, at most [width] pixels wide. */
    suspend fun screen(width: Int): ByteArray

    /**
     * A live stream of JPEG pictures of the PC's screen. Collecting it opens the connection and cancelling hangs up.
     * Fails with [app.fullcontrol.net.AgentError.StreamUnsupported] on an agent that is too old; then use [screen] repeatedly.
     */
    fun screenStream(width: Int, onOpened: (app.fullcontrol.net.AgentClient.ScreenStream) -> Unit = {}): Flow<ByteArray>

    /** Times the network between the phone and the PC, see [app.fullcontrol.net.AgentClient.linkTest]. */
    suspend fun linkTest(): app.fullcontrol.net.AgentClient.LinkTest
    suspend fun input(event: InputEvent)

    /** The text on the PC's clipboard ("" if there is none). */
    suspend fun clipboard(): String

    /** Puts [text] on the PC's clipboard. */
    suspend fun setClipboard(text: String)
}

/** A real PC through its agent. Only what the agent listed in [capabilities] is supported. */
class AgentPcApi(private val client: AgentClient, private val pc: Pc, private val capabilities: Set<String>) : PcApi {
    override fun supports(feature: Feature) = feature.id in capabilities

    override suspend fun power(action: PowerAction) {
        if (!supports(Feature.Power)) throw AgentError.Other("This PC's agent can't do that yet.")
        withContext(Dispatchers.IO) { client.power(pc, action.name.lowercase()) }
    }

    private fun nope(): Nothing = throw AgentError.Other("This PC's agent can't do that yet.")

    override suspend fun run(command: String, powershell: Boolean): CommandResult {
        if (!supports(Feature.Commands)) nope()
        if (powershell && !supports(Feature.PowerShell)) throw AgentError.Other("This PC's agent is too old for PowerShell. Update it, or choose Command Prompt.")
        val reply = withContext(Dispatchers.IO) { client.run(pc, command, shell = if (powershell) "powershell" else "cmd") }
        val notes = buildString {
            if (reply.timedOut) append("\n[stopped: the command ran too long]")
            if (reply.truncated) append("\n[output cut off]")
        }
        // Windows' own tidy-up: cmd leaves a trailing newline on most output.
        return CommandResult(reply.output.trimEnd() + notes, reply.exitCode)
    }

    override suspend fun screen(width: Int): ByteArray {
        if (!supports(Feature.Screen)) nope()
        return withContext(Dispatchers.IO) { client.screen(pc, width) }
    }

    override suspend fun clipboard(): String {
        if (!supports(Feature.Clipboard)) throw AgentError.Other("This PC's agent has no clipboard yet. Update the agent on the PC.")
        return withContext(Dispatchers.IO) { client.getClipboard(pc).text }
    }

    override suspend fun setClipboard(text: String) {
        if (!supports(Feature.Clipboard)) throw AgentError.Other("This PC's agent has no clipboard yet. Update the agent on the PC.")
        withContext(Dispatchers.IO) { client.setClipboard(pc, text) }
    }

    override suspend fun linkTest() = withContext(Dispatchers.IO) { client.linkTest(pc) }

    override fun screenStream(width: Int, onOpened: (app.fullcontrol.net.AgentClient.ScreenStream) -> Unit): Flow<ByteArray> {
        if (!supports(Feature.Screen)) nope()
        return flow {
            val stream = withContext(Dispatchers.IO) { client.openScreenStream(pc, width) }
            onOpened(stream)
            val queue = app.fullcontrol.net.ScreenQueue()
            val signal = kotlinx.coroutines.channels.Channel<Unit>(kotlinx.coroutines.channels.Channel.CONFLATED)
            val ended = java.util.concurrent.atomic.AtomicBoolean(false)
            val failure = java.util.concurrent.atomic.AtomicReference<Throwable?>(null)
            kotlinx.coroutines.coroutineScope {
                val reader = launch(Dispatchers.IO) {
                    try {
                        while (true) {
                            val message = stream.next() ?: break
                            while (queue.isFull()) kotlinx.coroutines.delay(5)
                            queue.push(message)
                            signal.trySend(Unit)
                        }
                    } catch (e: Throwable) {
                        failure.set(e)
                    } finally {
                        ended.set(true)
                        signal.trySend(Unit)
                    }
                }
                try {
                    while (true) {
                        val finished = ended.get() // read before looking at the queue, so nothing pushed before the end is missed
                        val message = queue.pop()
                        if (message != null) {
                            emit(message)
                        } else if (finished) {
                            failure.get()?.let { throw it }
                            break
                        } else {
                            signal.receive()
                        }
                    }
                } finally {
                    stream.close() // hanging up from here also wakes the reader if it is waiting for a picture
                    reader.cancel()
                }
            }
        }
    }

    override suspend fun input(event: InputEvent) {
        if (!supports(Feature.Screen)) nope()
        val json = JSONObject()
        when (event) {
            is InputEvent.Click -> json.put("type", "click").put("x", event.x.toDouble()).put("y", event.y.toDouble())
                .put("button", event.button).put("double", event.double)
            is InputEvent.Down -> json.put("type", "down").put("x", event.x.toDouble()).put("y", event.y.toDouble()).put("button", event.button)
            is InputEvent.Move -> json.put("type", "move").put("x", event.x.toDouble()).put("y", event.y.toDouble())
            is InputEvent.Up -> json.put("type", "up").put("x", event.x.toDouble()).put("y", event.y.toDouble()).put("button", event.button)
            is InputEvent.Scroll -> json.put("type", "scroll").put("dy", event.dy)
            is InputEvent.Text -> json.put("type", "text").put("text", event.text)
            is InputEvent.Key -> json.put("type", "key").put("key", event.key).put("modifiers", JSONArray(event.modifiers))
        }
        withContext(Dispatchers.IO) { client.input(pc, json) }
    }
}

/** Used when nothing is known about the PC (e.g. it is offline): nothing is supported. */
object UnsupportedApi : PcApi {
    override fun supports(feature: Feature) = false
    private fun nope(): Nothing = throw AgentError.Other("This PC's agent can't do that yet.")
    override suspend fun power(action: PowerAction) = nope()
    override suspend fun run(command: String, powershell: Boolean) = nope()
    override suspend fun screen(width: Int) = nope()
    override fun screenStream(width: Int, onOpened: (app.fullcontrol.net.AgentClient.ScreenStream) -> Unit): Flow<ByteArray> = nope()
    override suspend fun linkTest() = nope()
    override suspend fun input(event: InputEvent) = nope()
    override suspend fun clipboard() = nope()
    override suspend fun setClipboard(text: String) = nope()
}
