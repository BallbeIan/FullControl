package app.fullcontrol.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp
import app.fullcontrol.net.AgentError
import kotlinx.coroutines.launch

/** What the phone makes of a failed clipboard action. */
internal fun clipboardMessage(e: AgentError) = e.message ?: "That didn't work"

/**
 * Copy and paste between the phone and a PC, in both directions. Text only. The text being moved is shown in the box, so it can be
 * checked or edited before it is sent.
 */
@Composable
fun ClipboardScreen(vm: MainViewModel, pcId: String) {
    val pc = vm.pc(pcId)
    if (pc == null) {
        LaunchedEffect(Unit) { vm.back() }
        return
    }
    val phone = LocalClipboardManager.current
    val scope = rememberCoroutineScope()
    var text by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val online = vm.status[pc.id] is PcStatus.Online

    fun work(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                block()
            } catch (e: AgentError) {
                vm.say(clipboardMessage(e))
            } finally {
                busy = false
            }
        }
    }

    Page("Clipboard", back = pc.name, onBack = { vm.back() }) {
        item { SectionHeader("PC to phone") }
        item {
            Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
                Button(
                    {
                        work {
                            val fromPc = vm.clipboardOf(pc)
                            if (fromPc.isEmpty()) {
                                vm.say("The PC's clipboard has no text")
                            } else {
                                text = fromPc
                                phone.setText(AnnotatedString(fromPc))
                                vm.say("Copied to your phone")
                            }
                        }
                    },
                    enabled = online && !busy, modifier = Modifier.fillMaxWidth(),
                ) { Text("Copy the PC's clipboard to this phone") }
            }
            FooterText("Copy something on the PC, tap this, then paste it anywhere on your phone.")
        }

        item { SectionHeader("Phone to PC") }
        item {
            Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
                Button(
                    {
                        val fromPhone = phone.getText()?.text.orEmpty()
                        if (fromPhone.isEmpty()) {
                            vm.say("Your phone's clipboard has no text")
                        } else {
                            text = fromPhone
                            work {
                                vm.sendClipboard(pc, fromPhone)
                                vm.say("Sent. Paste it on the PC")
                            }
                        }
                    },
                    enabled = online && !busy, modifier = Modifier.fillMaxWidth(),
                ) { Text("Send this phone's clipboard to the PC") }
            }
            FooterText("Copy something on your phone, tap this, then paste it on the PC with Ctrl+V.")
        }

        item { SectionHeader("The text") }
        item {
            Grouped {
                Field(text, { text = it }, "Text to send, or what came from the PC", singleLine = false)
            }
        }
        item {
            Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
                OutlinedButton(
                    { work { vm.sendClipboard(pc, text); vm.say("Sent. Paste it on the PC") } },
                    enabled = online && !busy && text.isNotEmpty(), modifier = Modifier.fillMaxWidth(),
                ) { Text("Send the text above to the PC") }
            }
            FooterText("Text only, up to 1 MB. What you copy is sent straight to this PC over the same protected connection as everything else, and the app does not keep it.")
        }
    }
}
