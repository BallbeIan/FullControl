package app.fullcontrol

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import app.fullcontrol.ui.AddPcScreen
import app.fullcontrol.ui.ClipboardScreen
import app.fullcontrol.ui.CommandsScreen
import app.fullcontrol.ui.DetailScreen
import app.fullcontrol.ui.FullControlTheme
import app.fullcontrol.ui.HomeScreen
import app.fullcontrol.ui.RelayScreen
import app.fullcontrol.ui.MainViewModel
import app.fullcontrol.ui.Route
import app.fullcontrol.ui.ScreenViewScreen
import app.fullcontrol.ui.ToastHost

class MainActivity : ComponentActivity() {
    private val vm: MainViewModel by lazy { androidx.lifecycle.ViewModelProvider(this)[MainViewModel::class.java] }
    private var leftAt = 0L
    private var asking = false

    private val unlock = registerForActivityResult(androidx.activity.result.contract.ActivityResultContracts.StartActivityForResult()) { result ->
        asking = false
        if (result.resultCode == RESULT_OK) vm.locked = false
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent { FullControlTheme { AppRoot(vm, onUnlock = ::askToUnlock) } }
    }

    override fun onStart() {
        super.onStart()
        // Coming back after more than a minute away (the camera for scanning a code counts as away too): locked again.
        // (the clock that cannot be set back: changing the date on the phone does not extend the time it stays open)
        if (leftAt != 0L && android.os.SystemClock.elapsedRealtime() - leftAt > 60_000) vm.locked = true
        if (vm.lockApplies && vm.locked) askToUnlock()
    }

    override fun onStop() {
        super.onStop()
        leftAt = android.os.SystemClock.elapsedRealtime()
    }

    private fun askToUnlock() {
        if (asking) return
        val intent = vm.unlockIntent() ?: run { vm.locked = false; return }
        asking = true
        unlock.launch(intent)
    }
}

/** The whole app UI: whichever screen the view model says we're on, plus the toast. */
@Composable
fun AppRoot(vm: MainViewModel, onUnlock: () -> Unit = {}) {
    // Nothing of this app may appear in screenshots, screen recordings or the recent-apps picture: it shows the PC's desktop, command
    // output, and the field where a token is typed.
    val window = (androidx.compose.ui.platform.LocalContext.current as? android.app.Activity)?.window
    val hidden = vm.lockApplies && vm.locked
    // Always: even the list of PCs (names, addresses) stays out of screenshots, recordings and the recent-apps picture.
    androidx.compose.runtime.DisposableEffect(Unit) {
        window?.addFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE)
        onDispose { }
    }
    Surface(color = MaterialTheme.colorScheme.background) {
        BackHandler(enabled = vm.stack.size > 1) { vm.back() }
        if (hidden) { // nothing of the app is drawn until the phone has been unlocked
            Box(Modifier.fillMaxSize(), Alignment.Center) {
                androidx.compose.foundation.layout.Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    androidx.compose.material3.Text("FullControl is locked", style = MaterialTheme.typography.titleMedium)
                    androidx.compose.foundation.layout.Spacer(Modifier.padding(top = 16.dp))
                    androidx.compose.material3.Button(onClick = onUnlock) { androidx.compose.material3.Text("Unlock") }
                }
            }
            return@Surface
        }
        Box {
            when (val route = vm.route) {
                Route.Home -> HomeScreen(vm)
                Route.Add -> AddPcScreen(vm)
                Route.Relay -> RelayScreen(vm)
                is Route.Detail -> DetailScreen(vm, route.pcId)
                is Route.Commands -> CommandsScreen(vm, route.pcId, route.initial)
                is Route.Clipboard -> ClipboardScreen(vm, route.pcId)
                is Route.Screen -> ScreenViewScreen(vm, route.pcId)
            }
            ToastHost(
                vm.toast, onDone = vm::clearToast,
                modifier = Modifier.align(Alignment.BottomCenter).navigationBarsPadding().padding(bottom = 24.dp),
            )
        }
    }
}
