package app.fullcontrol.ui

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import app.fullcontrol.data.Pc

private val Green = Color(0xFF34C759)
private val Red = Color(0xFFFF3B30)
private val Orange = Color(0xFFFF9500)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreen(vm: MainViewModel, onAdd: () -> Unit) {
    var toRemove by remember { mutableStateOf<Pc?>(null) }

    // Check every PC whenever the app comes to the front.
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.refreshAll() }

    Scaffold(
        topBar = { TopAppBar(title = { Text("FullControl") }) },
        floatingActionButton = { ExtendedFloatingActionButton(onClick = onAdd) { Text("Add PC") } },
    ) { padding ->
        if (vm.pcs.isEmpty()) {
            Box(Modifier.fillMaxSize().padding(padding).padding(32.dp), contentAlignment = Alignment.Center) {
                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    Text(
                        "No PCs yet.\nRun the FullControl agent on a Windows PC, then tap Add PC.",
                        style = MaterialTheme.typography.bodyLarge,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                    OutlinedButton(onClick = vm::addDemoPcs) { Text("Or look around with demo PCs") }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize().padding(padding),
                contentPadding = PaddingValues(16.dp, 8.dp, 16.dp, 96.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                items(vm.pcs, key = { it.id }) { pc ->
                    PcCard(
                        pc = pc,
                        status = vm.status[pc.id] ?: PcStatus.Checking,
                        onRefresh = { vm.refresh(pc) },
                        onLongPress = { toRemove = pc },
                    )
                }
                item {
                    Text(
                        "Tap a PC to check it again. Press and hold to remove it.",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(top = 4.dp),
                    )
                }
            }
        }
    }

    toRemove?.let { pc ->
        AlertDialog(
            onDismissRequest = { toRemove = null },
            title = { Text("Remove ${pc.name}?") },
            text = { Text("The app forgets this PC and its token. The agent on the PC is not changed.") },
            confirmButton = { TextButton(onClick = { vm.remove(pc); toRemove = null }) { Text("Remove") } },
            dismissButton = { TextButton(onClick = { toRemove = null }) { Text("Cancel") } },
        )
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PcCard(pc: Pc, status: PcStatus, onRefresh: () -> Unit, onLongPress: () -> Unit) {
    val (color, headline, detail) = describe(status)
    Card(
        modifier = Modifier.fillMaxWidth().combinedClickable(onClick = onRefresh, onLongClick = onLongPress),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
    ) {
        Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(12.dp).background(color, CircleShape))
            Spacer(Modifier.width(14.dp))
            Column(Modifier.weight(1f)) {
                Text(pc.name, style = MaterialTheme.typography.titleMedium)
                Text(
                    if (pc.demo) "Demo PC, not a real computer" else "${pc.host}:${pc.port}",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Column(horizontalAlignment = Alignment.End) {
                Text(headline, style = MaterialTheme.typography.labelLarge, color = color)
                if (detail != null) {
                    Text(
                        detail,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

private fun describe(status: PcStatus): Triple<Color, String, String?> = when (status) {
    PcStatus.Checking -> Triple(Color.Gray, "Checking…", null)
    is PcStatus.Online -> Triple(Green, "Online", uptimeText(status.info.uptimeSeconds))
    PcStatus.Offline -> Triple(Red, "Offline", null)
    PcStatus.BadToken -> Triple(Orange, "Token rejected", "Remove and add again")
    PcStatus.CertChanged -> Triple(Orange, "Certificate changed", "Is this the same PC?")
}

private fun uptimeText(seconds: Long): String? {
    if (seconds < 0) return null
    val days = seconds / 86400
    val hours = seconds % 86400 / 3600
    val minutes = seconds % 3600 / 60
    return "up " + when {
        days > 0 -> "${days}d ${hours}h"
        hours > 0 -> "${hours}h ${minutes}m"
        else -> "${minutes}m"
    }
}
