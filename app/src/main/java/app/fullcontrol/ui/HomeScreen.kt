package app.fullcontrol.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Computer
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import app.fullcontrol.data.Pc

@Composable
fun HomeScreen(vm: MainViewModel) {
    // Check every PC whenever the app comes to the front.
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.refreshAll() }

    Page(
        "FullControl",
        trailing = {
            IconButton(onClick = { vm.open(Route.Add) }) {
                Icon(Icons.Rounded.Add, "Add a PC", tint = Hue.accent, modifier = Modifier.size(30.dp))
            }
        },
    ) {
        if (vm.pcs.isEmpty()) {
            item {
                Grouped(Modifier.padding(top = 16.dp)) {
                    Column(
                        Modifier.padding(horizontal = 20.dp, vertical = 24.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(14.dp),
                    ) {
                        Squircle(Icons.Rounded.Computer, Hue.accent, size = 56.dp)
                        Text("No PCs yet", style = MaterialTheme.typography.titleLarge)
                        Text(
                            "Run the FullControl agent on a Windows PC, then add it here.",
                            style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Hairline(startIndent = 0.dp)
                    TextButton({ vm.open(Route.Add) }, Modifier.padding(horizontal = 8.dp)) { Text("Add a PC") }
                    Hairline(startIndent = 0.dp)
                    TextButton(vm::addDemoPcs, Modifier.padding(horizontal = 8.dp)) { Text("Look around with demo PCs") }
                }
            }
        } else {
            item { SectionHeader("Your PCs") }
            item {
                Grouped {
                    vm.pcs.forEachIndexed { i, pc ->
                        if (i > 0) Hairline()
                        PcRow(pc, vm.status[pc.id] ?: PcStatus.Checking) { vm.open(Route.Detail(pc.id)) }
                    }
                }
            }
            item { FooterText("Tap a PC to control it.") }
        }
    }
}

@Composable
private fun PcRow(pc: Pc, status: PcStatus, onClick: () -> Unit) {
    val look = statusLook(status)
    ListRow(
        title = pc.name,
        subtitle = if (pc.demo) "Demo PC" else "${pc.host}:${pc.port}",
        onClick = onClick,
        leading = { Squircle(Icons.Rounded.Computer, Hue.accent) },
        trailing = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                StatusDot(look.color, 8.dp)
                Spacer(Modifier.width(6.dp))
                Text(look.headline, style = MaterialTheme.typography.bodyMedium, color = look.color)
                Chevron()
            }
        },
    )
}

/** How a status looks: its colour and a short label. */
data class StatusLook(val color: Color, val headline: String, val detail: String?)

@Composable
fun statusLook(status: PcStatus): StatusLook = when (status) {
    PcStatus.Checking -> StatusLook(Hue.gray, "Checking…", null)
    is PcStatus.Online -> StatusLook(Hue.green, "Online", uptimeText(status.info.uptimeSeconds))
    PcStatus.Offline -> StatusLook(Hue.red, "Offline", null)
    PcStatus.BadToken -> StatusLook(Hue.orange, "Token rejected", "Remove the PC and add it again")
    PcStatus.CertChanged -> StatusLook(Hue.orange, "Certificate changed", "Is this still the same PC?")
}

fun uptimeText(seconds: Long): String? {
    if (seconds < 0) return null
    val days = seconds / 86400
    val hours = seconds % 86400 / 3600
    val minutes = seconds % 3600 / 60
    return when {
        days > 0 -> "${days}d ${hours}h"
        hours > 0 -> "${hours}h ${minutes}m"
        else -> "${minutes}m"
    }
}
