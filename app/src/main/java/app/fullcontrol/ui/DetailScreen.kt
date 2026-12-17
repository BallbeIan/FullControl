package app.fullcontrol.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Bedtime
import androidx.compose.material.icons.rounded.ContentPaste
import androidx.compose.material.icons.rounded.DesktopWindows
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.PowerSettingsNew
import androidx.compose.material.icons.rounded.RestartAlt
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import app.fullcontrol.control.Feature
import app.fullcontrol.control.PowerAction

@Composable
fun DetailScreen(vm: MainViewModel, pcId: String) {
    val pc = vm.pc(pcId)
    if (pc == null) { // removed: leave this screen
        LaunchedEffect(Unit) { vm.back() }
        return
    }
    val status = vm.status[pc.id] ?: PcStatus.Checking
    val online = status is PcStatus.Online
    // Each group of controls is on only if the PC is online and its agent says it can do that.
    val powerOn = online && vm.supports(pc, Feature.Power)
    val commandsOn = online && vm.supports(pc, Feature.Commands)
    val screenOn = online && vm.supports(pc, Feature.Screen)
    val clipboardOn = online && vm.supports(pc, Feature.Clipboard)
    val needsNewerAgent = "This PC's agent can't do this yet. It arrives in a newer agent."
    var confirmPower by remember { mutableStateOf<PowerAction?>(null) }
    var confirmRemove by remember { mutableStateOf(false) }
    var infoOpen by rememberSaveable { mutableStateOf(false) }
    var powerOpen by rememberSaveable { mutableStateOf(false) }

    Page(pc.name, back = "PCs", onBack = { vm.back() }) {
        // ---- Wake up: only for a PC that can't be reached ----
        if (!online && status != PcStatus.Checking) {
            item { Spacer(Modifier.padding(top = 8.dp)) }
            item {
                Grouped {
                    ListRow(
                        "Wake up this PC",
                        subtitle = if (pc.macs.isEmpty()) "Needs the PC to be seen online once with agent 1.17 or newer" else "Sends a Wake-on-LAN signal over your network",
                        enabled = pc.macs.isNotEmpty(), onClick = { vm.wake(pc) },
                        leading = { Squircle(Icons.Rounded.PowerSettingsNew, if (pc.macs.isEmpty()) Hue.gray else Hue.green) },
                    )
                }
                FooterText("Works on the same network as the PC (not through Tailscale). The PC must be set up for it: in the FullControl window on the PC choose Prepare for Wake-on-LAN, and switch on Wake on LAN in its BIOS.")
            }
        }

        // ---- Screen, first: it is what this app is mostly for ----
        item { Spacer(Modifier.padding(top = 8.dp)) }
        item {
            Grouped {
                ListRow(
                    "View screen", subtitle = "See the PC's screen and control it", enabled = screenOn,
                    onClick = { vm.open(Route.Screen(pc.id)) },
                    leading = { Squircle(Icons.Rounded.DesktopWindows, if (screenOn) Hue.accent else Hue.gray) }, trailing = { Chevron() },
                )
            }
            if (online && !screenOn) FooterText(needsNewerAgent)
        }

        // ---- Info (a dropdown) ----
        item {
            val look = statusLook(status)
            Spacer(Modifier.padding(top = 20.dp))
            Grouped {
                Dropdown(
                    "Info", open = infoOpen, onToggle = { infoOpen = !infoOpen },
                    summary = {
                        StatusDot(look.color, 8.dp)
                        Spacer(Modifier.width(6.dp))
                        Text(look.headline, style = MaterialTheme.typography.bodyMedium, color = look.color)
                    },
                ) {
                    InfoRow("Address", "${pc.host}:${pc.port}")
                    if (status is PcStatus.Online) {
                        val info = status.info
                        Hairline(16.dp)
                        InfoRow("System", "${info.os.replaceFirstChar { it.uppercase() }} · ${info.arch}")
                        uptimeText(info.uptimeSeconds)?.let {
                            Hairline(16.dp)
                            InfoRow("Uptime", it)
                        }
                        Hairline(16.dp)
                        InfoRow("Agent", "version ${info.agentVersion}")
                    }
                    if (!online && status != PcStatus.Checking) {
                        Hairline(16.dp)
                        ListRow("Check again", titleColor = Hue.accent, onClick = { vm.refresh(pc) })
                    }
                    Hairline(16.dp)
                    ListRow("Remove PC", titleColor = Hue.red, onClick = { confirmRemove = true })
                }
            }
            val note = when {
                !online && status != PcStatus.Checking -> look.detail ?: "This PC can't be reached, so its controls are switched off."
                else -> null
            }
            if (note != null) FooterText(note)
        }

        // ---- Power (a dropdown) ----
        item {
            Spacer(Modifier.padding(top = 20.dp))
            Grouped {
                Dropdown("Power", open = powerOpen, onToggle = { powerOpen = !powerOpen }, enabled = powerOn) {
                    PowerRow(PowerAction.Lock, Icons.Rounded.Lock, Hue.blue, powerOn) { vm.power(pc, PowerAction.Lock) }
                    Hairline()
                    PowerRow(PowerAction.Sleep, Icons.Rounded.Bedtime, Hue.purple, powerOn) { confirmPower = PowerAction.Sleep }
                    Hairline()
                    PowerRow(PowerAction.Restart, Icons.Rounded.RestartAlt, Hue.orange, powerOn) { confirmPower = PowerAction.Restart }
                    Hairline()
                    PowerRow(PowerAction.Shutdown, Icons.Rounded.PowerSettingsNew, Hue.red, powerOn) { confirmPower = PowerAction.Shutdown }
                }
            }
            if (online && !powerOn) FooterText(needsNewerAgent)
        }

        // ---- Clipboard ----
        item {
            Spacer(Modifier.padding(top = 20.dp))
            Grouped {
                ListRow(
                    "Clipboard", subtitle = "Copy and paste between this phone and the PC", enabled = clipboardOn,
                    onClick = { vm.open(Route.Clipboard(pc.id)) },
                    leading = { Squircle(Icons.Rounded.ContentPaste, Hue.orange) }, trailing = { Chevron() },
                )
            }
            if (online && !clipboardOn) FooterText("The clipboard needs the FullControl agent 1.28 or newer on this PC. Update it from the PC's window.")
        }

        // ---- Commands, last ----
        item { SectionHeader("Commands") }
        item {
            Grouped {
                vm.shortcuts.forEach { s ->
                    ListRow(
                        s.name, subtitle = s.command, enabled = commandsOn,
                        onClick = { vm.open(Route.Commands(pc.id, s.command)) },
                        leading = { Squircle(Icons.Rounded.Terminal, Hue.teal) }, trailing = { Chevron() },
                    )
                    Hairline()
                }
                ListRow(
                    "Run a command…", enabled = commandsOn, onClick = { vm.open(Route.Commands(pc.id)) },
                    leading = { Squircle(Icons.Rounded.Terminal, Hue.gray) }, trailing = { Chevron() },
                )
            }
            if (online && !commandsOn) FooterText(needsNewerAgent)
        }
    }

    confirmPower?.let { action ->
        AlertDialog(
            onDismissRequest = { confirmPower = null },
            title = { Text("${action.label} ${pc.name}?") },
            text = {
                Text(
                    when (action) {
                        PowerAction.Sleep -> "The PC goes to sleep. You can't reach it until someone wakes it."
                        PowerAction.Restart -> "Anything unsaved on the PC will be lost."
                        else -> "Anything unsaved on the PC will be lost, and you can't switch it back on from here."
                    },
                )
            },
            confirmButton = {
                TextButton({ vm.power(pc, action); confirmPower = null }) { Text(action.label, color = Hue.red) }
            },
            dismissButton = { TextButton({ confirmPower = null }) { Text("Cancel") } },
        )
    }
    if (confirmRemove) {
        AlertDialog(
            onDismissRequest = { confirmRemove = false },
            title = { Text("Remove ${pc.name}?") },
            text = { Text("The app forgets this PC and its token. The agent on the PC is not changed.") },
            confirmButton = { TextButton({ confirmRemove = false; vm.remove(pc) }) { Text("Remove", color = Hue.red) } },
            dismissButton = { TextButton({ confirmRemove = false }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun PowerRow(action: PowerAction, icon: androidx.compose.ui.graphics.vector.ImageVector, color: androidx.compose.ui.graphics.Color, enabled: Boolean, onClick: () -> Unit) {
    ListRow(
        action.label, enabled = enabled, onClick = onClick,
        leading = { Squircle(icon, if (enabled) color else Hue.gray) },
        trailing = { Chevron() },
    )
}

/** A row that opens and closes the rows under it (a "popdown"), all inside one grouped card. */
@Composable
private fun Dropdown(
    title: String,
    open: Boolean,
    onToggle: () -> Unit,
    enabled: Boolean = true,
    summary: (@Composable androidx.compose.foundation.layout.RowScope.() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val turn by androidx.compose.animation.core.animateFloatAsState(if (open) 180f else 0f, label = "chevron")
    ListRow(
        title, enabled = enabled, onClick = onToggle,
        trailing = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (summary != null) summary()
                Icon(
                    Icons.Rounded.KeyboardArrowDown, if (open) "Close" else "Open",
                    Modifier.padding(start = 4.dp).size(24.dp).graphicsLayer { rotationZ = turn },
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        },
    )
    androidx.compose.animation.AnimatedVisibility(open && enabled) {
        Column {
            Hairline()
            content()
        }
    }
}
