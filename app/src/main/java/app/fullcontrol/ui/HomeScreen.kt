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
import androidx.compose.material.icons.rounded.Download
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
import androidx.compose.runtime.remember
import app.fullcontrol.net.Discovery
import app.fullcontrol.net.NetworkState
import app.fullcontrol.net.PcPath

@Composable
fun HomeScreen(vm: MainViewModel) {
    // Check every PC whenever the app comes to the front.
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vm.refreshAll() }
    // Look for a newer version once per opening of the app, quietly.
    androidx.compose.runtime.LaunchedEffect(Unit) { if (vm.update is UpdateState.Unknown) vm.checkForUpdate(quiet = true) }

    Page(
        "FullControl",
        trailing = {
            IconButton(onClick = { vm.open(Route.Add) }) {
                Icon(Icons.Rounded.Add, "Add a PC", tint = Hue.accent, modifier = Modifier.size(30.dp))
            }
        },
    ) {
        item {
            val net = vm.network
            val reach = remember(net, vm.networkTick, vm.pcs, vm.relay) {
                val saved = vm.pcs.flatMap { listOf(it.host) + it.knownHosts } + (vm.relay?.let { listOf(it.host) + it.knownHosts } ?: emptyList())
                // With nothing saved to compare with, being on Wi-Fi or Ethernet counts as being at home.
                val atHome = PcPath.onSameNetwork(saved, Discovery.localNetworks().map { it.address to it.prefix }) ?: net.local
                net.reach(atHome)
            }
            Grouped(Modifier.padding(top = 12.dp)) {
                Row(Modifier.padding(horizontal = 16.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    StatusDot(if (reach.good) Hue.green else Hue.red, 8.dp)
                    Spacer(Modifier.width(10.dp))
                    Text(reach.text, style = MaterialTheme.typography.bodyMedium)
                }
            }
        }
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
                }
            }
        } else {
            item { SectionHeader("Your PCs") }
            item {
                Grouped {
                    vm.pcs.forEachIndexed { i, pc ->
                        if (i > 0) Hairline()
                        PcRow(pc, vm.status[pc.id] ?: PcStatus.Checking, vm.network) { vm.open(Route.Detail(pc.id)) }
                    }
                }
            }
            item { FooterText("Tap a PC to control it.") }
        }
        item { SectionHeader("This app") }
        item {
            Grouped {
                if (vm.deviceHasLock) {
                    ListRow(
                        "Ask for the phone's lock", subtitle = "Needed to open FullControl, which controls your PCs",
                        onClick = { vm.setLock(!vm.lockOn) },
                        trailing = { androidx.compose.material3.Switch(checked = vm.lockOn, onCheckedChange = { vm.setLock(it) }) },
                    )
                    Hairline(16.dp)
                }
                ListRow(
                    "Wake relay",
                    subtitle = vm.relay?.let { "${it.host}" } ?: "Wake PCs from away, through a machine at home",
                    onClick = { vm.open(Route.Relay) },
                    trailing = { Chevron() },
                )
                Hairline(16.dp)
                UpdateRow(vm)
            }
        }
        if (!vm.deviceHasLock) item { FooterText("This phone has no screen lock, so anyone who picks it up can use FullControl. Set a PIN, pattern or fingerprint in the phone's settings to protect it.") }
        item { FooterText("FullControl ${vm.appVersion}. Updates come from the project's GitHub releases and are checked before you install them.") }
    }
}

@Composable
private fun PcRow(pc: Pc, status: PcStatus, net: NetworkState, onClick: () -> Unit) {
    val look = statusLook(status)
    val (path, problem) = PcPath.describe(pc.host, net)
    ListRow(
        title = pc.name,
        subtitle = "${pc.host}:${pc.port} · $path" + if (problem) " ⚠" else "",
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

@Composable
private fun UpdateRow(vm: MainViewModel) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val state = vm.update
    val (title, subtitle, action) = when (state) {
        UpdateState.Unknown -> Triple("Check for updates", null, { vm.checkForUpdate() })
        UpdateState.Checking -> Triple("Checking for updates…", null, null)
        is UpdateState.UpToDate -> Triple("You have the newest version", "Version ${state.version}. Tap to check again.", { vm.checkForUpdate() })
        is UpdateState.Available -> Triple("Version ${state.release.version} is available", "Tap to download it.", { vm.downloadUpdate() })
        is UpdateState.Downloading -> Triple("Downloading ${state.release.version}…", null, null)
        is UpdateState.Ready -> Triple("Install version ${state.release.version}", "Downloaded and checked. Tap to install.", { installUpdate(context, state.apk) })
        is UpdateState.Failed -> Triple("Update problem", state.message + " Tap to try again.", { vm.checkForUpdate() })
    }
    ListRow(
        title = title, subtitle = subtitle, onClick = action,
        titleColor = if (state is UpdateState.Available || state is UpdateState.Ready) Hue.accent else Color.Unspecified,
        leading = { Squircle(Icons.Rounded.Download, if (state is UpdateState.Failed) Hue.orange else Hue.accent) },
        trailing = {
            if (state is UpdateState.Checking || state is UpdateState.Downloading) {
                androidx.compose.material3.CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp, color = Hue.accent)
            }
        },
    )
}

/** Hands the downloaded APK to Android's installer, first sending the person to the setting that lets this app do so. */
private fun installUpdate(context: android.content.Context, apk: java.io.File) {
    if (!context.packageManager.canRequestPackageInstalls()) {
        context.startActivity(
            android.content.Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, android.net.Uri.parse("package:${context.packageName}"))
                .addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK),
        )
        return
    }
    val uri = androidx.core.content.FileProvider.getUriForFile(context, "${context.packageName}.updates", apk)
    context.startActivity(
        android.content.Intent(android.content.Intent.ACTION_VIEW)
            .setDataAndType(uri, "application/vnd.android.package-archive")
            .addFlags(android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION or android.content.Intent.FLAG_ACTIVITY_NEW_TASK),
    )
}
