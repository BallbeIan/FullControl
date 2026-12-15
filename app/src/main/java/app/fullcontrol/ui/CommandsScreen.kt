package app.fullcontrol.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

private val TerminalBackground = Color(0xFF0C0C0E)
private val TerminalText = Color(0xFFD4D4D8)
private val TerminalPrompt = Color(0xFF4ADE80)
private val TerminalError = Color(0xFFFF6B6B)

@Composable
fun CommandsScreen(vm: MainViewModel, pcId: String, initial: String) {
    val pc = vm.pc(pcId)
    if (pc == null) {
        LaunchedEffect(Unit) { vm.back() }
        return
    }
    var text by rememberSaveable { mutableStateOf("") }
    var naming by remember { mutableStateOf(false) }
    val entries = vm.history[pc.id].orEmpty()
    val online = vm.status[pc.id] is PcStatus.Online

    // Opened from a shortcut: run it straight away, once.
    LaunchedEffect(Unit) {
        if (initial.isNotEmpty()) {
            vm.run(pc, initial)
            vm.replaceTop(Route.Commands(pc.id))
        }
    }

    fun run() {
        vm.run(pc, text)
        text = ""
    }

    Page("Commands", back = pc.name, onBack = { vm.back() }) {
        item { SectionHeader("Run on ${pc.name}") }
        item {
            Grouped {
                Field(
                    text, { text = it }, "Command, e.g. ipconfig", mono = true,
                    keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, capitalization = KeyboardCapitalization.None, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { if (online) run() }),
                )
            }
        }
        item {
            Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
                androidx.compose.material3.Button({ run() }, enabled = online && text.isNotBlank(), modifier = Modifier.weight(1f)) { Text("Run") }
                TextButton({ naming = true }, enabled = text.isNotBlank()) { Text("Save as shortcut") }
            }
        }

        if (entries.isNotEmpty()) {
            item { SectionHeader("Output") }
            items(entries.asReversed()) { entry ->
                Column(
                    Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp)
                        .background(TerminalBackground, RoundedCornerShape(12.dp)).padding(12.dp),
                ) {
                    Text("> ${entry.command}", color = TerminalPrompt, fontFamily = FontFamily.Monospace, fontSize = 13.sp)
                    val result = entry.result
                    Text(
                        when {
                            result == null -> "Running…"
                            result.output.isEmpty() -> "(no output)"
                            else -> result.output
                        },
                        color = if (result != null && result.exitCode != 0) TerminalError else TerminalText,
                        fontFamily = FontFamily.Monospace, fontSize = 13.sp, lineHeight = 17.sp, softWrap = false,
                        modifier = Modifier.padding(top = 4.dp).horizontalScroll(rememberScrollState()),
                    )
                }
            }
            item { TextButton({ vm.clearHistory(pc) }, Modifier.padding(horizontal = 8.dp)) { Text("Clear output") } }
        }

        item { SectionHeader("Shortcuts") }
        item {
            Grouped {
                if (vm.shortcuts.isEmpty()) {
                    ListRow("No shortcuts yet", subtitle = "Type a command and choose Save as shortcut.")
                }
                vm.shortcuts.forEachIndexed { i, s ->
                    if (i > 0) Hairline()
                    ListRow(
                        s.name, subtitle = s.command, enabled = online,
                        onClick = { vm.run(pc, s.command) },
                        leading = { Squircle(Icons.Rounded.Terminal, Hue.teal) },
                        trailing = {
                            IconButton({ vm.deleteShortcut(s) }, Modifier.size(32.dp)) {
                                Icon(Icons.Rounded.Delete, "Delete shortcut", tint = MaterialTheme.colorScheme.outline)
                            }
                        },
                    )
                }
            }
        }
    }

    if (naming) {
        var name by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { naming = false },
            title = { Text("Name this shortcut") },
            text = {
                Column {
                    Text(text.trim(), fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall)
                    androidx.compose.material3.OutlinedTextField(name, { name = it }, singleLine = true, label = { Text("Name") })
                }
            },
            confirmButton = {
                TextButton({ vm.saveShortcut(name.ifBlank { text.trim() }, text); naming = false }) { Text("Save") }
            },
            dismissButton = { TextButton({ naming = false }) { Text("Cancel") } },
        )
    }
}
