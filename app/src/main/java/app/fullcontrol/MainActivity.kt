package app.fullcontrol

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.material3.Surface
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.lifecycle.viewmodel.compose.viewModel
import app.fullcontrol.ui.AddPcScreen
import app.fullcontrol.ui.FullControlTheme
import app.fullcontrol.ui.HomeScreen
import app.fullcontrol.ui.MainViewModel

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            FullControlTheme {
                Surface {
                    val vm: MainViewModel = viewModel()
                    var adding by rememberSaveable { mutableStateOf(false) }
                    if (adding) {
                        // Back steps through the add flow first, then leaves it.
                        BackHandler { if (vm.add.stage == app.fullcontrol.ui.AddStage.Address) adding = false else vm.backInAdd() }
                        AddPcScreen(vm, onClose = { adding = false })
                    } else {
                        HomeScreen(vm, onAdd = { vm.startAdd(); adding = true })
                    }
                }
            }
        }
    }
}
