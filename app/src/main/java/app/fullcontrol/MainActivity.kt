package app.fullcontrol

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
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
import app.fullcontrol.ui.CommandsScreen
import app.fullcontrol.ui.DetailScreen
import app.fullcontrol.ui.FullControlTheme
import app.fullcontrol.ui.HomeScreen
import app.fullcontrol.ui.MainViewModel
import app.fullcontrol.ui.Route
import app.fullcontrol.ui.ScreenViewScreen
import app.fullcontrol.ui.ToastHost

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent { FullControlTheme { AppRoot(viewModel()) } }
    }
}

/** The whole app UI: whichever screen the view model says we're on, plus the toast. */
@Composable
fun AppRoot(vm: MainViewModel) {
    // The PC's desktop, command output and the token field must not appear in screenshots, screen recordings or the recent-apps picture.
    val window = (androidx.compose.ui.platform.LocalContext.current as? android.app.Activity)?.window
    val secure = vm.route.let { it is Route.Screen || it is Route.Commands || it is Route.Add }
    androidx.compose.runtime.DisposableEffect(secure) {
        if (secure) window?.addFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE)
        onDispose { window?.clearFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE) }
    }
    Surface(color = MaterialTheme.colorScheme.background) {
        BackHandler(enabled = vm.stack.size > 1) { vm.back() }
        Box {
            when (val route = vm.route) {
                Route.Home -> HomeScreen(vm)
                Route.Add -> AddPcScreen(vm)
                is Route.Detail -> DetailScreen(vm, route.pcId)
                is Route.Commands -> CommandsScreen(vm, route.pcId, route.initial)
                is Route.Screen -> ScreenViewScreen(vm, route.pcId)
            }
            ToastHost(
                vm.toast, onDone = vm::clearToast,
                modifier = Modifier.align(Alignment.BottomCenter).navigationBarsPadding().padding(bottom = 24.dp),
            )
        }
    }
}
