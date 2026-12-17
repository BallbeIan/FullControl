package app.fullcontrol.ui

import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.emitAll
import kotlinx.coroutines.flow.flow
import android.app.Application
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import androidx.compose.runtime.mutableStateListOf
import app.fullcontrol.control.CommandResult
import app.fullcontrol.control.AgentPcApi
import app.fullcontrol.control.Feature
import app.fullcontrol.control.InputEvent
import app.fullcontrol.net.NetworkMonitor
import app.fullcontrol.net.NetworkState
import app.fullcontrol.control.PcApi
import app.fullcontrol.control.PowerAction
import app.fullcontrol.control.UnsupportedApi
import app.fullcontrol.data.Pc
import app.fullcontrol.data.PairingLink
import app.fullcontrol.data.RelayStore
import app.fullcontrol.data.PcStore
import app.fullcontrol.data.Shortcut
import app.fullcontrol.data.ShortcutStore
import app.fullcontrol.net.AgentClient
import app.fullcontrol.net.AgentError
import app.fullcontrol.net.AgentInfo
import app.fullcontrol.net.ApkSigner
import app.fullcontrol.net.AppUpdater
import app.fullcontrol.net.Discovery
import app.fullcontrol.net.WakeOnLan
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.util.UUID

sealed interface PcStatus {
    data object Checking : PcStatus
    data class Online(val info: AgentInfo) : PcStatus
    data object Offline : PcStatus
    data object BadToken : PcStatus
    data object CertChanged : PcStatus
}

enum class AddStage { Address, ConfirmCertificate, Token }

/** Where the user is in the app. The view model keeps a back stack of these. */
sealed interface Route {
    data object Home : Route
    data object Add : Route
    data class Detail(val pcId: String) : Route
    data class Commands(val pcId: String, val initial: String = "") : Route
    data class Clipboard(val pcId: String) : Route
    data class Screen(val pcId: String) : Route
    data object Relay : Route
}

/** One run in the command window: what was typed and what came back (null while still running). */
data class CommandEntry(val command: String, val result: CommandResult?, val powershell: Boolean = false)

data class AddState(
    val stage: AddStage = AddStage.Address,
    val host: String = "",
    val port: String = "8443",
    val token: String = "",
    val fingerprint: String = "",
    val busy: Boolean = false,
    val error: String? = null,
)

/** Where the app's own update is: nothing known yet, looking, up to date, a newer version, downloading, or failed. */
sealed interface UpdateState {
    data object Unknown : UpdateState
    data object Checking : UpdateState
    data class UpToDate(val version: String) : UpdateState
    data class Available(val release: AppUpdater.Release) : UpdateState
    data class Downloading(val release: AppUpdater.Release) : UpdateState
    data class Ready(val release: AppUpdater.Release, val apk: java.io.File) : UpdateState
    data class Failed(val message: String) : UpdateState
}

class MainViewModel(app: Application) : AndroidViewModel(app) {
    private val store = PcStore(app)
    private val client = AgentClient()

    // ---- The wake relay: wakes PCs from away (over a VPN), where the phone's own wake packet cannot reach ----

    private val relayStore = RelayStore(app)
    var relay by androidx.compose.runtime.mutableStateOf<Pc?>(relayStore.load())
        private set
    var relayBusy by androidx.compose.runtime.mutableStateOf(false)
        private set
    var relayError by androidx.compose.runtime.mutableStateOf<String?>(null)
        private set

    /** Adds the relay from its QR code (`FW1/...`): the first address that answers with the pinned certificate and token is used. */
    fun pairRelay(text: String) {
        val link = PairingLink.parse(text, "FW1") ?: run {
            relayError = "That is not a wake relay's code. On the relay machine run: fullcontrol-relay pair"
            return
        }
        relayBusy = true
        relayError = null
        viewModelScope.launch {
            var failure: Throwable? = null
            for (host in link.hosts) {
                val candidate = Pc("relay", "Wake relay", host, link.port, link.token, link.fingerprint, knownHosts = link.hosts)
                val result = withContext(Dispatchers.IO) { runCatching { client.relayInfo(candidate) } }
                if (result.isSuccess) {
                    relay = candidate
                    relayStore.save(candidate)
                    relayBusy = false
                    say("Wake relay added")
                    return@launch
                }
                failure = result.exceptionOrNull()
                if (failure is AgentError.Unauthorized) break
            }
            relayBusy = false
            relayError = when (failure) {
                is AgentError.Unauthorized -> "The relay did not accept the code. Was a new token made? Run pair on the relay again."
                else -> "Could not reach the relay at ${link.hosts.joinToString(" or ")}. Is this phone on the home network or the VPN (Tailscale)?"
            }
        }
    }

    fun removeRelay() {
        relay = null
        relayStore.save(null)
        say("Wake relay removed")
    }

    fun testRelay() {
        val r = relay ?: return
        viewModelScope.launch {
            val result = withContext(Dispatchers.IO) { runCatching { client.relayInfo(r) } }
            say(if (result.isSuccess) "The relay answers" else (result.exceptionOrNull()?.message ?: "The relay did not answer"))
        }
    }

    /** What the phone is connected to (Wi-Fi, mobile data, a VPN, nothing). Updated as it changes. */
    var network by androidx.compose.runtime.mutableStateOf(NetworkState(wifi = true)) // until the first report
        private set

    /** Goes up on every network change, even one that leaves [network] equal (from one Wi-Fi to another): the addresses differ. */
    var networkTick by androidx.compose.runtime.mutableIntStateOf(0)
        private set
    private val networkMonitor = NetworkMonitor(app) { network = it; networkTick++ }.also { it.start() }

    override fun onCleared() {
        networkMonitor.stop()
        super.onCleared()
    }

    // ---- App lock: the phone's own screen lock (PIN, pattern, password or fingerprint) is asked before the app opens ----

    private val settings = app.getSharedPreferences("settings", android.content.Context.MODE_PRIVATE)
    private val keyguard = app.getSystemService(android.app.KeyguardManager::class.java)

    /** The person chose to have the app asked for the phone's lock (on unless they switch it off). */
    var lockOn by mutableStateOf(settings.getBoolean("lock", true))
        private set

    /** The lock only exists if this phone has a screen lock at all. */
    val deviceHasLock: Boolean get() = keyguard?.isDeviceSecure == true

    /** True while the app is hidden behind the lock: at the start, and again after it was left for a while. */
    var locked by mutableStateOf(true)

    val lockApplies: Boolean get() = lockOn && deviceHasLock

    fun setLock(on: Boolean) {
        lockOn = on
        settings.edit().putBoolean("lock", on).apply()
    }

    fun unlockIntent(): android.content.Intent? =
        keyguard?.createConfirmDeviceCredentialIntent("Unlock FullControl", "FullControl controls your PCs, so it asks for your phone's lock.")

    var pcs by mutableStateOf(store.load())
        private set
    val status = mutableStateMapOf<String, PcStatus>()

    var add by mutableStateOf(AddState())
        private set

    // ---- The app's own updates ----

    private val updater = AppUpdater()
    var update by mutableStateOf<UpdateState>(UpdateState.Unknown)
        private set

    /** The version of this app, for example "1.4". */
    val appVersion: String = (app.packageManager.getPackageInfo(app.packageName, 0).versionName ?: "0").substringBefore('-')

    /** Asks GitHub for the newest release. [quiet] checks (the automatic one when the app opens) don't show errors. */
    fun checkForUpdate(quiet: Boolean = false) {
        if (update is UpdateState.Checking || update is UpdateState.Downloading) return
        val before = update
        update = UpdateState.Checking
        viewModelScope.launch {
            update = try {
                val latest = withContext(Dispatchers.IO) { updater.latest() }
                if (AppUpdater.isNewer(latest.version, appVersion)) UpdateState.Available(latest) else UpdateState.UpToDate(appVersion)
            } catch (e: AppUpdater.UpdateException) {
                if (quiet) (if (before is UpdateState.Checking) UpdateState.Unknown else before) else UpdateState.Failed(e.message ?: "Could not check for updates.")
            }
        }
    }

    /** Downloads the update (checking it against its checksum); the screen then offers to install it. */
    fun downloadUpdate() {
        val available = update as? UpdateState.Available ?: return
        update = UpdateState.Downloading(available.release)
        viewModelScope.launch {
            update = try {
                val dir = java.io.File(getApplication<Application>().cacheDir, "updates")
                val app = getApplication<Application>()
                val file = withContext(Dispatchers.IO) { updater.download(available.release, dir) }
                // A release from anyone but the publisher could never be installed over this app anyway: say so now, clearly.
                if (!app.packageName.endsWith(".debug") && !ApkSigner.sameSigner(app.packageManager, app.packageName, file)) {
                    file.delete()
                    throw AppUpdater.UpdateException("The downloaded update is not signed by the same key as this app, so it was not used.")
                }
                UpdateState.Ready(available.release, file)
            } catch (e: AppUpdater.UpdateException) {
                UpdateState.Failed(e.message ?: "The download failed.")
            }
        }
    }

    // ---- Navigation ----

    val stack = mutableStateListOf<Route>(Route.Home)
    val route: Route get() = stack.last()

    fun open(route: Route) {
        if (route is Route.Add) startAdd()
        stack.add(route)
    }

    /** Back: steps through the add flow first, then pops a screen. Returns false at the home screen. */
    fun back(): Boolean {
        if (route is Route.Add && add.stage != AddStage.Address) {
            backInAdd()
            return true
        }
        if (stack.size <= 1) return false
        stack.removeAt(stack.lastIndex)
        return true
    }

    /** Leaves the add flow entirely (back only steps back through it). */
    fun close() {
        if (stack.size > 1) stack.removeAt(stack.lastIndex)
    }

    fun replaceTop(route: Route) {
        stack[stack.lastIndex] = route
    }

    fun pc(id: String): Pc? = pcs.firstOrNull { it.id == id }

    // ---- Messages shown briefly at the bottom of the screen ----

    var toast by mutableStateOf<String?>(null)
        private set

    fun say(message: String) {
        toast = message
    }

    fun clearToast() {
        toast = null
    }

    // ---- Controlling a PC ----

    /** Rebuilt each time from what the PC's agent last said it can do. */
    private fun api(pc: Pc): PcApi {
        val info = (status[pc.id] as? PcStatus.Online)?.info ?: return UnsupportedApi
        // always the PC's newest address: it may have been found again at a new one since the screen was opened
        return AgentPcApi(client, pcs.firstOrNull { it.id == pc.id } ?: pc, info.capabilities)
    }

    fun supports(pc: Pc, feature: Feature) = api(pc).supports(feature)


    /** Runs a control request, turning a failure into a message instead of a crash. */
    private fun control(pc: Pc, block: suspend (PcApi) -> Unit) {
        viewModelScope.launch {
            try {
                block(api(pc))
            } catch (e: AgentError) {
                say(e.message ?: "Something went wrong")
            }
        }
    }

    fun power(pc: Pc, action: PowerAction) = control(pc) { api ->
        api.power(action)
        when (action) {
            PowerAction.Lock -> say("${pc.name} is locked")
            else -> {
                say("${action.doing} ${pc.name}…")
                status[pc.id] = PcStatus.Offline
                if (action == PowerAction.Restart) {
                    // Keep checking (every 10 s, for up to 3 minutes) so the PC turns green when it is back.
                    for (attempt in 1..18) {
                        delay(10_000)
                        val now = withContext(Dispatchers.IO) { check(pc) }
                        if (pcs.any { it.id == pc.id }) status[pc.id] = now
                        if (now is PcStatus.Online) break
                    }
                }
            }
        }
    }

    /** Times the network between the phone and a PC (delay and a plain download), for the screen view's Speed readout. */
    suspend fun linkTest(pc: Pc) = api(pc).linkTest()

    /**
     * The PC's screen as a stream of JPEG pictures: the live stream if the agent has it, otherwise (an older agent)
     * one picture after another, about ten a second. Ends if the connection drops; the caller reconnects.
     */
    fun screenFrames(pc: Pc, width: Int, onOpened: (AgentClient.ScreenStream) -> Unit = {}): Flow<ScreenFrame> = flow {
        try {
            emitAll(api(pc).screenStream(width, onOpened).map { ScreenFrame(it, live = true) })
        } catch (e: AgentError.StreamUnsupported) {
            while (true) {
                val started = System.nanoTime()
                emit(ScreenFrame(api(pc).screen(width), live = false))
                delay((100 - (System.nanoTime() - started) / 1_000_000).coerceAtLeast(10))
            }
        }
    }

    private val inputLock = Mutex()

    @Volatile private var pendingMove: InputEvent.Move? = null

    /** Pointer movement while dragging: if the last one has not been sent yet it is replaced, so a slow connection never builds a queue. */
    fun sendMove(pc: Pc, event: InputEvent.Move) {
        val waiting = pendingMove != null
        pendingMove = event
        if (waiting) return
        viewModelScope.launch {
            inputLock.withLock {
                val next = pendingMove ?: return@withLock
                pendingMove = null
                try { api(pc).input(next) } catch (e: AgentError) { }
            }
        }
    }
    private var lastInputError: String? = null

    /** Sends a click, scroll, typing or key to the PC. Events go one at a time, in the order they were made. */
    fun sendInput(pc: Pc, event: InputEvent) {
        viewModelScope.launch {
            inputLock.withLock {
                try {
                    api(pc).input(event)
                    lastInputError = null
                } catch (e: AgentError) {
                    // Say it once, not for every event of a gesture.
                    if (e.message != lastInputError) say(e.message ?: "The PC refused that")
                    lastInputError = e.message
                }
            }
        }
    }


    // ---- Clipboard ----

    suspend fun clipboardOf(pc: Pc): String = api(pc).clipboard()
    suspend fun sendClipboard(pc: Pc, text: String) = api(pc).setClipboard(text)

    // ---- Commands ----

    private val shortcutStore = ShortcutStore(app)
    var shortcuts by mutableStateOf(shortcutStore.load())
        private set

    fun saveShortcut(name: String, command: String) {
        shortcuts = shortcuts + Shortcut(name.trim(), command.trim())
        shortcutStore.save(shortcuts)
    }

    fun deleteShortcut(shortcut: Shortcut) {
        shortcuts = shortcuts - shortcut
        shortcutStore.save(shortcuts)
    }

    /** What was run on each PC this session, oldest first. Not saved. */
    val history = mutableStateMapOf<String, List<CommandEntry>>()

    /** Which shell commands run in: PowerShell unless the person chose Command Prompt (kept between sessions). */
    var powershell by androidx.compose.runtime.mutableStateOf(settings.getBoolean("powershell", true))
        private set

    fun choosePowershell(on: Boolean) {
        powershell = on
        settings.edit().putBoolean("powershell", on).apply()
    }

    /** True if this PC's agent can run PowerShell (agent 1.26 and newer); older ones only have Command Prompt. */
    fun canPowershell(pc: Pc) = (status[pc.id] as? PcStatus.Online)?.info?.capabilities?.contains(Feature.PowerShell.id) == true

    fun run(pc: Pc, command: String) {
        val text = command.trim()
        if (text.isEmpty()) return
        val ps = powershell && canPowershell(pc)
        val before = history[pc.id].orEmpty()
        history[pc.id] = before + CommandEntry(text, null, ps)
        viewModelScope.launch {
            val result = try {
                api(pc).run(text, ps)
            } catch (e: AgentError) {
                CommandResult(e.message ?: "Failed", 1)
            }
            history[pc.id] = history[pc.id].orEmpty().map { if (it.command == text && it.result == null) it.copy(result = result) else it }
        }
    }

    fun clearHistory(pc: Pc) {
        history.remove(pc.id)
    }

    fun refreshAll() = pcs.forEach(::refresh)

    fun refresh(pc: Pc) {
        status[pc.id] = PcStatus.Checking
        viewModelScope.launch {
            val result = withContext(Dispatchers.IO) { check(pc) }
            // The PC may have been removed while the check was running.
            if (pcs.any { it.id == pc.id }) status[pc.id] = result
        }
    }

    fun remove(pc: Pc) {
        pcs = pcs.filterNot { it.id == pc.id }
        status.remove(pc.id)
        history.remove(pc.id)
        store.save(pcs)
    }

    private suspend fun check(start: Pc): PcStatus {
        val pc = pcs.firstOrNull { it.id == start.id } ?: start
        return try {
            val info = client.info(pc)
            remember(pc, pc.host, info.addresses, info.macs)
            PcStatus.Online(info)
        } catch (e: AgentError) {
            when (e) {
                is AgentError.Unauthorized -> PcStatus.BadToken
                is AgentError.CertMismatch -> PcStatus.CertChanged
                else -> locate(pc) ?: PcStatus.Offline
            }
        }
    }

    private val lastSearch = HashMap<String, Long>()

    /**
     * The PC stopped answering at its saved address (a restart can give it a new one). Try its other known addresses and its name,
     * then search the home network for it by its certificate. If it is found the new address is saved, and the PC is online again.
     */
    private suspend fun locate(pc: Pc): PcStatus? {
        val finder = AgentClient(timeoutMs = 1500)
        for (host in pc.knownHosts.filter { it != pc.host }) {
            val info = runCatching { finder.info(pc.copy(host = host)) }.getOrNull() ?: continue
            remember(pc, host, info.addresses, info.macs)
            return PcStatus.Online(info)
        }
        val now = System.currentTimeMillis()
        if (now - (lastSearch[pc.id] ?: 0L) < 60_000) return null // a PC that is simply switched off is not searched for every refresh
        lastSearch[pc.id] = now
        val quick = AgentClient(timeoutMs = 700)
        val address = Discovery.find(pc.fingerprint, Discovery.localNetworks(), except = (pc.knownHosts + pc.host).toSet()) {
            runCatching { quick.fingerprintOf(it, pc.port) }.getOrNull()
        } ?: return null
        val info = runCatching { finder.info(pc.copy(host = address)) }.getOrNull() ?: return null
        remember(pc, address, info.addresses, info.macs)
        return PcStatus.Online(info)
    }

    /** Saves [host] as the PC's address, and everything the PC says about its own addresses as other ways to find it. */
    private fun remember(pc: Pc, host: String, addresses: List<String>, macs: List<String> = emptyList()) {
        val current = pcs.firstOrNull { it.id == pc.id } ?: return
        val known = (listOf(host) + addresses + current.knownHosts).distinct().take(8)
        val cards = macs.ifEmpty { current.macs } // an older agent doesn't say: keep what was learned before
        if (current.host == host && current.knownHosts == known && current.macs == cards) return
        pcs = pcs.map { if (it.id == pc.id) it.copy(host = host, knownHosts = known, macs = cards) else it }
        store.save(pcs)
    }

    /**
     * Wake-on-LAN: broadcasts the magic packet for the PC's network cards, then checks every 5 seconds (up to 3 minutes) so the
     * PC turns green when it is back. Works only on the PC's own network, and only if the PC is set up for it.
     */
    fun wake(pc: Pc) {
        val macs = (pcs.firstOrNull { it.id == pc.id } ?: pc).macs
        if (macs.isEmpty()) return say("This app doesn't know ${pc.name}'s hardware address yet. Open it once while the PC is on, with agent 1.17 or newer.")
        viewModelScope.launch {
            withContext(Dispatchers.IO) { WakeOnLan.send(macs, Discovery.localNetworks()) }
            // Away from home the phone's own packet goes nowhere: the relay at home sends it on the home network.
            val r = relay
            if (r != null) {
                val asked = withContext(Dispatchers.IO) { runCatching { client.relayWake(r, macs) } }
                if (asked.isFailure) say("The relay could not be reached: ${asked.exceptionOrNull()?.message ?: "no answer"}")
                else say("Wake signal sent to ${pc.name} (also through the relay)…")
            } else if (!network.local) {
                say("Wake signal sent, but this phone is not on the home network, so it will only arrive if the PC is on this network. Set up a wake relay to wake it from away.")
            } else say("Wake signal sent to ${pc.name}…")
            status[pc.id] = PcStatus.Checking
            for (attempt in 1..36) {
                delay(5_000)
                val now = withContext(Dispatchers.IO) { check(pc) }
                if (pcs.none { it.id == pc.id }) return@launch
                status[pc.id] = now
                if (now is PcStatus.Online) { say("${pc.name} is awake"); return@launch }
                if (attempt == 36) say("${pc.name} didn't wake up. Is Wake-on-LAN switched on in its BIOS and Windows, and is it on the same network?")
            }
        }
    }

    /** For the screen view: the stream was lost, so look for the PC at another address. True if it was found. */
    suspend fun relocate(pc: Pc): Boolean {
        val result = withContext(Dispatchers.IO) { check(pc) }
        if (pcs.any { it.id == pc.id }) status[pc.id] = result
        return result is PcStatus.Online
    }

    // ---- Adding a PC: address, then confirm the certificate fingerprint, then the token ----

    fun startAdd() {
        add = AddState()
    }

    fun editAdd(transform: (AddState) -> AddState) {
        add = transform(add).copy(error = null)
    }

    /** Step back, e.g. from the fingerprint check to the address. */
    fun backInAdd() {
        add = when (add.stage) {
            AddStage.Address -> add
            AddStage.ConfirmCertificate -> add.copy(stage = AddStage.Address, fingerprint = "", error = null)
            AddStage.Token -> add.copy(stage = AddStage.ConfirmCertificate, error = null)
        }
    }

    fun lookUp() {
        val host = add.host.trim()
        val port = add.port.trim().toIntOrNull()
        if (host.isEmpty()) return fail("Enter the PC's address.")
        if (port == null || port !in 1..65535) return fail("Enter a port between 1 and 65535.")
        add = add.copy(busy = true, error = null)
        viewModelScope.launch {
            val result = withContext(Dispatchers.IO) { runCatching { client.fingerprintOf(host, port) } }
            add = result.fold(
                onSuccess = { add.copy(busy = false, stage = AddStage.ConfirmCertificate, fingerprint = it) },
                onFailure = { add.copy(busy = false, error = "Could not reach $host:$port. Is the agent running on that PC?") },
            )
        }
    }

    fun confirmCertificate() {
        add = add.copy(stage = AddStage.Token, error = null)
    }

    fun verifyAndSave(onSaved: () -> Unit) {
        val token = add.token.trim()
        if (token.isEmpty()) return fail("Enter the token printed by the agent.")
        val candidate = Pc(
            id = UUID.randomUUID().toString(),
            name = add.host.trim(),
            host = add.host.trim(),
            port = add.port.trim().toInt(),
            token = token,
            fingerprint = add.fingerprint,
        )
        add = add.copy(busy = true, error = null)
        viewModelScope.launch {
            val result = withContext(Dispatchers.IO) { runCatching { client.info(candidate) } }
            result.onSuccess { info ->
                val pc = candidate.copy(name = info.name.ifBlank { candidate.host }, knownHosts = info.addresses, macs = info.macs)
                pcs = pcs + pc
                store.save(pcs)
                status[pc.id] = PcStatus.Online(info)
                add = AddState()
                onSaved()
            }.onFailure { e ->
                add = add.copy(
                    busy = false,
                    error = when (e) {
                        is AgentError.Unauthorized -> "That token was not accepted. Check it against the agent's window."
                        is AgentError.CertMismatch -> "The certificate changed while connecting. Start again."
                        else -> "Lost contact with the PC. Try again."
                    },
                )
            }
        }
    }

    /**
     * Adds a PC from a scanned QR code. The code carries the certificate fingerprint, so there is nothing to compare by
     * eye: it tries each address in the code (local and Tailscale) until one answers with that exact certificate.
     */
    fun pairFromScan(text: String, onSaved: () -> Unit) {
        val link = PairingLink.parse(text) ?: return fail("That is not a FullControl pairing code. Use the one the agent shows.")
        add = add.copy(busy = true, error = null)
        viewModelScope.launch {
            var failure: Throwable? = null
            for (host in link.hosts) {
                val candidate = Pc(UUID.randomUUID().toString(), host, host, link.port, link.token, link.fingerprint)
                val result = withContext(Dispatchers.IO) { runCatching { client.info(candidate) } }
                val info = result.getOrNull()
                if (info == null) {
                    // A bad token is the same on every address, so stop; anything else, try the next address.
                    failure = result.exceptionOrNull()
                    if (failure is AgentError.Unauthorized) break
                    continue
                }
                // Scanning the same PC again replaces its entry (new token, or a different address) instead of duplicating it.
                val pc = candidate.copy(name = info.name.ifBlank { candidate.name }, knownHosts = (link.hosts + info.addresses).distinct(), macs = info.macs)
                pcs = pcs.filterNot { it.fingerprint == pc.fingerprint } + pc
                store.save(pcs)
                status[pc.id] = PcStatus.Online(info)
                add = AddState()
                say("Added ${pc.name}")
                onSaved()
                return@launch
            }
            add = add.copy(
                busy = false,
                error = when (failure) {
                    is AgentError.Unauthorized -> "The PC did not accept the code. Was the agent reinstalled? Show a new code on the PC."
                    else -> "Could not reach the PC at ${link.hosts.joinToString(" or ")}. Is this phone on the same network, or on Tailscale?"
                },
            )
        }
    }

    private fun fail(message: String) {
        add = add.copy(error = message)
    }
}

/** One picture of a PC's screen. [live] is false when the agent is too old for the stream and pictures come one by one. */
class ScreenFrame(val bytes: ByteArray, val live: Boolean)
