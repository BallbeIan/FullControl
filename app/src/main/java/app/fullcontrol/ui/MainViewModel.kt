package app.fullcontrol.ui

import android.app.Application
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import app.fullcontrol.data.Pc
import app.fullcontrol.data.PcStore
import app.fullcontrol.net.AgentClient
import app.fullcontrol.net.AgentError
import app.fullcontrol.net.AgentInfo
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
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

data class AddState(
    val stage: AddStage = AddStage.Address,
    val host: String = "",
    val port: String = "8443",
    val token: String = "",
    val fingerprint: String = "",
    val busy: Boolean = false,
    val error: String? = null,
)

class MainViewModel(app: Application) : AndroidViewModel(app) {
    private val store = PcStore(app)
    private val client = AgentClient()

    var pcs by mutableStateOf(store.load())
        private set
    val status = mutableStateMapOf<String, PcStatus>()

    var add by mutableStateOf(AddState())
        private set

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
        store.save(pcs)
    }

    private suspend fun check(pc: Pc): PcStatus {
        if (pc.demo) {
            delay(600) // long enough to see the "Checking" state
            return demoStatus(pc)
        }
        return try {
            PcStatus.Online(client.info(pc))
        } catch (e: AgentError) {
            when (e) {
                is AgentError.Unauthorized -> PcStatus.BadToken
                is AgentError.CertMismatch -> PcStatus.CertChanged
                else -> PcStatus.Offline
            }
        }
    }

    /** Adds the made-up PCs (once) so the app can be explored without a real agent. */
    fun addDemoPcs() {
        val fresh = demoPcs().filter { demo -> pcs.none { it.id == demo.id } }
        if (fresh.isEmpty()) return
        pcs = pcs + fresh
        store.save(pcs)
        fresh.forEach(::refresh)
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
                val pc = candidate.copy(name = info.name.ifBlank { candidate.host })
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

    private fun fail(message: String) {
        add = add.copy(error = message)
    }
}
