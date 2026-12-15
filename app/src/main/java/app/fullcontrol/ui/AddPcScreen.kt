package app.fullcontrol.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions

@Composable
fun AddPcScreen(vm: MainViewModel) {
    val state = vm.add
    val scanner = rememberLauncherForActivityResult(ScanContract()) { result ->
        result.contents?.let { vm.pairFromScan(it, onSaved = vm::close) }
    }
    val scan = {
        scanner.launch(
            ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE).setPrompt("Point at the QR code shown by the agent")
                .setBeepEnabled(false).setOrientationLocked(false),
        )
    }
    Page("Add a PC", back = if (state.stage == AddStage.Address) "PCs" else "Back", onBack = { vm.back() }) {
        when (state.stage) {
            AddStage.Address -> {
                item { FooterText("Run the FullControl agent on the PC: it shows a QR code. Scan it here and the PC is added, nothing to type.") }
                item { PrimaryButton(if (state.busy) "Connecting…" else "Scan QR code", scan, Modifier.padding(top = 4.dp), enabled = !state.busy) }
                item { Error(state.error) }
                item { SectionHeader("Or enter it by hand") }
                item { FooterText("A local IP address, a Tailscale address or a computer name. You will then compare a certificate code and type the token.") }
                item {
                    Grouped {
                        Field(state.host, { v -> vm.editAdd { it.copy(host = v) } }, "Address", keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri))
                        Hairline(16.dp)
                        Field(state.port, { v -> vm.editAdd { it.copy(port = v.filter(Char::isDigit)) } }, "Port", keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                    }
                }
                item { PrimaryButton(if (state.busy) "Connecting…" else "Connect", vm::lookUp, Modifier.padding(top = 20.dp), enabled = !state.busy) }
            }

            AddStage.ConfirmCertificate -> {
                item { SectionHeader("Is this the right PC?") }
                item {
                    Grouped {
                        Text(
                            state.fingerprint.chunked(8).joinToString(" "),
                            Modifier.padding(16.dp), fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodyLarge,
                        )
                    }
                }
                item {
                    FooterText(
                        "The agent prints a line starting \"Certificate SHA-256\". It must be the same as the code above. " +
                            "This stops another device on the network from pretending to be your PC.",
                    )
                }
                item {
                    Row(
                        Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 20.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        OutlinedButton(vm::backInAdd, Modifier.weight(1f)) { Text("Doesn't match") }
                        androidx.compose.material3.Button(vm::confirmCertificate, Modifier.weight(1f)) { Text("It matches") }
                    }
                }
            }

            AddStage.Token -> {
                item { FooterText("Enter the token the agent printed (the line starting \"Token\").") }
                item { SectionHeader("Token") }
                item {
                    Grouped {
                        Field(
                            state.token, { v -> vm.editAdd { it.copy(token = v) } }, "Token", mono = true, singleLine = false,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, autoCorrectEnabled = false),
                        )
                    }
                }
                item { Error(state.error) }
                item {
                    PrimaryButton(if (state.busy) "Checking…" else "Add PC", { vm.verifyAndSave(onSaved = vm::close) }, Modifier.padding(top = 20.dp), enabled = !state.busy)
                }
            }
        }
    }
}

@Composable
private fun Error(message: String?) {
    if (message != null) {
        Text(
            message, Modifier.padding(start = 20.dp, end = 20.dp, top = 10.dp),
            color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium,
        )
    }
}
