package app.fullcontrol.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Bedtime
import androidx.compose.material.icons.rounded.DesktopWindows
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.PowerSettingsNew
import androidx.compose.material.icons.rounded.RestartAlt
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.material.icons.rounded.SkipPrevious
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material.icons.rounded.VolumeOff
import androidx.compose.material.icons.rounded.VolumeUp
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.unit.dp
import app.fullcontrol.control.Feature
import app.fullcontrol.control.MediaKey
import app.fullcontrol.control.PowerAction
import app.fullcontrol.data.Pc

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
    val mediaOn = online && vm.supports(pc, Feature.Media)
    val commandsOn = online && vm.supports(pc, Feature.Commands)
    val screenOn = online && vm.supports(pc, Feature.Screen)
    val needsNewerAgent = "This PC's agent can't do this yet. It arrives in a newer agent."
    var confirmPower by remember { mutableStateOf<PowerAction?>(null) }
    var confirmRemove by remember { mutableStateOf(false) }

    LaunchedEffect(pc.id, mediaOn) { if (mediaOn) vm.loadMedia(pc) }

    Page(pc.name, back = "PCs", onBack = { vm.back() }) {
        // ---- Status ----
        item { Spacer(Modifier.padding(top = 8.dp)) }
        item {
            val look = statusLook(status)
            Grouped {
                ListRow("Status", trailing = {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        StatusDot(look.color, 8.dp)
                        Spacer(Modifier.width(6.dp))
                        Text(look.headline, style = MaterialTheme.typography.bodyLarge, color = look.color)
                    }
                })
                Hairline(16.dp)
                InfoRow("Address", if (pc.demo) "Demo PC" else "${pc.host}:${pc.port}")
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
            }
            val note = when {
                !online && status != PcStatus.Checking -> look.detail ?: "This PC can't be reached, so its controls are switched off."
                else -> null
            }
            if (note != null) FooterText(note)
        }

        // ---- Power ----
        item { SectionHeader("Power") }
        item {
            Grouped {
                PowerRow(PowerAction.Lock, Icons.Rounded.Lock, Hue.blue, powerOn) { vm.power(pc, PowerAction.Lock) }
                Hairline()
                PowerRow(PowerAction.Sleep, Icons.Rounded.Bedtime, Hue.purple, powerOn) { confirmPower = PowerAction.Sleep }
                Hairline()
                PowerRow(PowerAction.Restart, Icons.Rounded.RestartAlt, Hue.orange, powerOn) { confirmPower = PowerAction.Restart }
                Hairline()
                PowerRow(PowerAction.Shutdown, Icons.Rounded.PowerSettingsNew, Hue.red, powerOn) { confirmPower = PowerAction.Shutdown }
            }
            if (online && !powerOn) FooterText(needsNewerAgent)
        }

        // ---- Media and volume ----
        item { SectionHeader("Media & volume") }
        item {
            Grouped { MediaPanel(vm, pc, mediaOn) }
            if (online && !mediaOn) FooterText(needsNewerAgent)
        }

        // ---- Commands ----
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

        // ---- Screen ----
        item { SectionHeader("Screen") }
        item {
            Grouped {
                ListRow(
                    "View screen", subtitle = "See the PC's screen and click on it", enabled = screenOn,
                    onClick = { vm.open(Route.Screen(pc.id)) },
                    leading = { Squircle(Icons.Rounded.DesktopWindows, if (screenOn) Hue.blue else Hue.gray) }, trailing = { Chevron() },
                )
            }
            if (online && !screenOn) FooterText(needsNewerAgent)
        }

        // ---- Remove ----
        item {
            Grouped(Modifier.padding(top = 28.dp)) {
                ListRow("Remove PC", titleColor = Hue.red, onClick = { confirmRemove = true })
            }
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

@Composable
private fun MediaPanel(vm: MainViewModel, pc: Pc, enabled: Boolean) {
    val state = vm.media[pc.id]
    var sliding by remember(pc.id) { mutableStateOf<Float?>(null) }
    Column(Modifier.padding(16.dp).alpha(if (enabled) 1f else 0.4f)) {
        Text(state?.title ?: "Nothing playing", style = MaterialTheme.typography.titleMedium, maxLines = 1)
        Text(
            state?.artist ?: "—", style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1,
        )
        Row(
            Modifier.fillMaxWidth().padding(vertical = 8.dp),
            horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton({ vm.mediaKey(pc, MediaKey.Previous) }, enabled = enabled) {
                Icon(Icons.Rounded.SkipPrevious, "Previous", Modifier.size(34.dp))
            }
            Spacer(Modifier.width(12.dp))
            IconButton(
                { vm.mediaKey(pc, MediaKey.PlayPause) }, Modifier.size(60.dp).background(Hue.accent, CircleShape), enabled = enabled,
            ) {
                Icon(
                    if (state?.playing == true) Icons.Rounded.Pause else Icons.Rounded.PlayArrow,
                    if (state?.playing == true) "Pause" else "Play", Modifier.size(34.dp), tint = androidx.compose.ui.graphics.Color.White,
                )
            }
            Spacer(Modifier.width(12.dp))
            IconButton({ vm.mediaKey(pc, MediaKey.Next) }, enabled = enabled) {
                Icon(Icons.Rounded.SkipNext, "Next", Modifier.size(34.dp))
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton({ vm.mediaKey(pc, MediaKey.Mute) }, enabled = enabled) {
                Icon(if (state?.muted == true) Icons.Rounded.VolumeOff else Icons.Rounded.VolumeUp, "Mute")
            }
            Slider(
                value = sliding ?: (state?.volume ?: 0).toFloat(),
                onValueChange = { sliding = it },
                onValueChangeFinished = { sliding?.let { vm.setVolume(pc, it.toInt()) }; sliding = null },
                valueRange = 0f..100f, enabled = enabled, modifier = Modifier.weight(1f),
                colors = SliderDefaults.colors(thumbColor = Hue.accent, activeTrackColor = Hue.accent),
            )
            Text(
                "${(sliding ?: (state?.volume ?: 0).toFloat()).toInt()}%", Modifier.width(44.dp),
                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
