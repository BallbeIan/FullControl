package app.fullcontrol.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions

/** Set up (or remove) the wake relay. */
@Composable
fun RelayScreen(vm: MainViewModel) {
    val scanner = rememberLauncherForActivityResult(ScanContract()) { result -> result.contents?.let { vm.pairRelay(it) } }
    val scan = {
        scanner.launch(
            ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE).setPrompt("Point at the QR code shown by the relay")
                .setBeepEnabled(false).setOrientationLocked(false),
        )
    }
    val relay = vm.relay
    Page("Wake relay", back = "Back", onBack = { vm.back() }) {
        item {
            FooterText(
                "A sleeping PC can only be woken by a signal on its own network, which a phone away from home (on Tailscale) cannot send. " +
                    "The relay is a small program on a machine that is always on at home, such as your Proxmox server. The phone asks it " +
                    "over the VPN and it sends the wake signal. Install it with the one-line command in the README (\"Wake relay\"), then scan the code it shows.",
            )
        }
        if (relay == null) {
            item { PrimaryButton(if (vm.relayBusy) "Connecting…" else "Scan the relay's QR code", scan, Modifier.padding(top = 4.dp), enabled = !vm.relayBusy) }
            item { Error(vm.relayError) }
        } else {
            item {
                Grouped {
                    ListRow("Relay", subtitle = "${relay.host}:${relay.port}" + if (relay.token.isEmpty()) " · needs pairing again" else "")
                }
            }
            item { TextButton({ vm.testRelay() }, Modifier.padding(horizontal = 8.dp)) { Text("Test the connection") } }
            item { PrimaryButton("Scan a new code", scan, Modifier.padding(top = 4.dp), enabled = !vm.relayBusy) }
            item { Error(vm.relayError) }
            item { TextButton({ vm.removeRelay() }, Modifier.padding(horizontal = 8.dp)) { Text("Remove the relay") } }
        }
    }
}
