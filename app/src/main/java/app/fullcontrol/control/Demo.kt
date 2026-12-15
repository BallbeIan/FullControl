package app.fullcontrol.control

import kotlinx.coroutines.delay

/** What happened to the demo PCs this session (resets when the app restarts): which ones have been switched off. */
object DemoWorld {
    val off = mutableSetOf<String>()
}

/** A pretend PC: keeps its own volume and music, and "shuts down" for real inside [DemoWorld]. */
class DemoPcApi(private val id: String, private val name: String) : PcApi {
    override fun supports(feature: Feature) = true

    private val tracks = listOf("Midnight City" to "M83", "Resonance" to "HOME", "Nightcall" to "Kavinsky", "Tech Noir" to "Gunship")
    private var track = 0
    private var playing = true
    private var volume = 40
    private var muted = false

    private fun state() = MediaState(tracks[track].first, tracks[track].second, playing, volume, muted)

    override suspend fun power(action: PowerAction) {
        delay(300)
        if (action != PowerAction.Lock) DemoWorld.off += id
    }

    override suspend fun media(): MediaState {
        delay(150)
        return state()
    }

    override suspend fun mediaKey(key: MediaKey): MediaState {
        delay(150)
        when (key) {
            MediaKey.PlayPause -> playing = !playing
            MediaKey.Next -> { track = (track + 1) % tracks.size; playing = true }
            MediaKey.Previous -> { track = (track - 1 + tracks.size) % tracks.size; playing = true }
            MediaKey.Mute -> muted = !muted
        }
        return state()
    }

    override suspend fun setVolume(percent: Int): MediaState {
        delay(100)
        volume = percent.coerceIn(0, 100)
        if (volume > 0) muted = false
        return state()
    }

    override suspend fun run(command: String): CommandResult {
        delay(400)
        return DemoShell.run(command, name)
    }

    // The demo's screen is drawn by the app itself (see ScreenViewScreen), so there is no picture to fetch.
    override suspend fun screen(width: Int): ByteArray = throw app.fullcontrol.net.AgentError.Other("Demo PCs draw their own screen.")
    override suspend fun input(event: InputEvent) = delay(50)
}

/** A tiny fake Windows command prompt, so commands have something to answer with. */
object DemoShell {
    fun run(command: String, pcName: String): CommandResult {
        val text = command.trim()
        val word = text.substringBefore(' ').lowercase()
        val user = pcName.lowercase().replace(' ', '-')
        return when {
            text.isEmpty() -> CommandResult("", 0)
            word == "hostname" -> CommandResult(user, 0)
            word == "whoami" -> CommandResult("$user\\user", 0)
            word == "ver" -> CommandResult("Microsoft Windows [Version 10.0.22631.4602]", 0)
            word == "echo" -> CommandResult(text.substringAfter(' ', ""), 0)
            word == "ipconfig" -> CommandResult(
                "Windows IP Configuration\n\nEthernet adapter Ethernet:\n\n" +
                    "   IPv4 Address. . . . . . . . . . . : 192.168.1.42\n" +
                    "   Subnet Mask . . . . . . . . . . . : 255.255.255.0\n" +
                    "   Default Gateway . . . . . . . . . : 192.168.1.1", 0,
            )
            word == "tasklist" -> CommandResult(
                "Image Name                     PID Mem Usage\n" +
                    "========================= ====== ===========\n" +
                    "System                         4        148 K\n" +
                    "explorer.exe                5120    142,560 K\n" +
                    "chrome.exe                  7788    310,284 K\n" +
                    "Spotify.exe                 9012    118,904 K\n" +
                    "fullcontrol-agent.exe       3344     14,220 K", 0,
            )
            word == "dir" -> CommandResult(
                " Directory of C:\\Users\\user\n\n" +
                    "12/12/2026  09:14    <DIR>          Desktop\n" +
                    "12/12/2026  09:14    <DIR>          Documents\n" +
                    "12/14/2026  18:02    <DIR>          Downloads\n" +
                    "               0 File(s)              0 bytes", 0,
            )
            else -> CommandResult("'$word' is not recognized as an internal or external command,\noperable program or batch file.", 1)
        }
    }
}
