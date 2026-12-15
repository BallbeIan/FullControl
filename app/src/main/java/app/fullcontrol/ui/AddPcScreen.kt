package app.fullcontrol.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AddPcScreen(vm: MainViewModel, onClose: () -> Unit) {
    val state = vm.add
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text("Add a PC") },
                navigationIcon = { TextButton(onClick = onClose) { Text("Cancel") } },
            )
        },
    ) { padding ->
        Column(
            Modifier.padding(padding).padding(20.dp).verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            when (state.stage) {
                AddStage.Address -> {
                    Text(
                        "Run the FullControl agent on the PC. Then enter its address: a local IP address, a " +
                            "Tailscale address or a computer name.",
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    OutlinedTextField(
                        value = state.host,
                        onValueChange = { v -> vm.editAdd { it.copy(host = v) } },
                        label = { Text("Address") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = state.port,
                        onValueChange = { v -> vm.editAdd { it.copy(port = v.filter(Char::isDigit)) } },
                        label = { Text("Port") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Error(state.error)
                    Button(onClick = vm::lookUp, enabled = !state.busy, modifier = Modifier.fillMaxWidth()) {
                        Text(if (state.busy) "Connecting…" else "Connect")
                    }
                    TextButton(onClick = { vm.addDemoPcs(); onClose() }, modifier = Modifier.fillMaxWidth()) {
                        Text("Or look around with demo PCs")
                    }
                }

                AddStage.ConfirmCertificate -> {
                    Text("Is this the right PC?", style = MaterialTheme.typography.titleMedium)
                    Text(
                        "The agent prints a line starting \"Certificate SHA-256\". It must be the same as the code " +
                            "below. This stops another device on the network from pretending to be your PC.",
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    Text(
                        state.fingerprint.chunked(8).joinToString(" "),
                        fontFamily = FontFamily.Monospace,
                        style = MaterialTheme.typography.bodyLarge,
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.fillMaxWidth()) {
                        OutlinedButton(onClick = vm::backInAdd) { Text("Doesn't match") }
                        Button(onClick = vm::confirmCertificate) { Text("It matches") }
                    }
                }

                AddStage.Token -> {
                    Text(
                        "Enter the token the agent printed (the line starting \"Token\").",
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    OutlinedTextField(
                        value = state.token,
                        onValueChange = { v -> vm.editAdd { it.copy(token = v) } },
                        label = { Text("Token") },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, autoCorrectEnabled = false),
                        textStyle = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Error(state.error)
                    Button(
                        onClick = { vm.verifyAndSave(onSaved = onClose) },
                        enabled = !state.busy,
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(if (state.busy) "Checking…" else "Add PC") }
                }
            }
        }
    }
}

@Composable
private fun Error(message: String?) {
    if (message != null) Text(message, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
}
