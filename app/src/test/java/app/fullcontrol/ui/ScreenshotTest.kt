package app.fullcontrol.ui

import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.background
import android.app.Application
import android.graphics.Bitmap
import android.graphics.Canvas
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.test.core.app.ApplicationProvider
import app.fullcontrol.AppRoot
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import java.io.File
import java.util.concurrent.TimeUnit

/**
 * Renders the app's screens to PNGs in app/build/shots so the design can be reviewed without a phone.
 * Run: ./gradlew :app:testDebugUnitTest --tests '*ScreenshotTest*'
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ScreenshotTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val out = File(System.getProperty("user.dir"), "build/shots").apply { mkdirs() }

    private fun vm() = MainViewModel(ApplicationProvider.getApplicationContext<Application>())

    private fun settle() {
        // Status checks hop to a background thread and back, so give them real time to come home.
        repeat(12) {
            Thread.sleep(60)
            ShadowLooper.idleMainLooper(400, TimeUnit.MILLISECONDS)
        }
        compose.waitForIdle()
    }

    private fun shot(name: String) {
        settle()
        val root = compose.activity.window.decorView
        val bmp = Bitmap.createBitmap(root.width, root.height, Bitmap.Config.ARGB_8888)
        root.draw(Canvas(bmp))
        File(out, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun show(vm: MainViewModel, dark: Boolean) {
        compose.setContent { FullControlTheme(forceDark = dark) { AppRoot(vm) } }
    }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun homeEmptyLight() { show(vm(), false); shot("home-empty-light") }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun addStages() {
        val v = vm(); v.open(Route.Add); show(v, false); shot("add-1-address")
        v.editAdd { it.copy(stage = AddStage.ConfirmCertificate, fingerprint = "44df7cdf01819fe514893c8d1dce117e94e7a6c1d11220b15697c31156da9484") }
        shot("add-2-confirm")
        v.editAdd { it.copy(stage = AddStage.Token) }
        shot("add-3-token")
    }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun speedPanel() {
        val speed = SpeedState().apply {
            updates = "25/s · 12 KB · 2.4 Mbit/s"; delay = "40 ms (worst 120)"; lastTap = "first change 234 ms, last +2857 ms"
            connection = "live stream"; acks = "120 ok · 0 failed · 85 ms"; pc = "capture 12 · encode 4 · send 0 · wait 30 ms"
            network = "80 ms delay · 6.2 Mbit/s (5.9 over 3 MB)"
            tapChanges.addAll(listOf("+234 ms · 5 KB · captured +190 · transit 44", "+732 ms · 210 KB · captured +640 · transit 92"))
        }
        compose.setContent {
            FullControlTheme(forceDark = true) {
                androidx.compose.foundation.layout.Box(androidx.compose.ui.Modifier.fillMaxSize().background(androidx.compose.ui.graphics.Color(0xFF3A5A8C))) {
                    SpeedPanel(speed, androidx.compose.ui.Modifier.align(androidx.compose.ui.Alignment.BottomCenter))
                }
            }
        }
        shot("speed-panel-compact")
        compose.onNodeWithText("Details").performClick()
        shot("speed-panel-details")
    }

    private fun detailWithOnlinePc(dark: Boolean): MainViewModel {
        val pc = app.fullcontrol.data.Pc("pc1", "Desktop", "100.64.0.7", 8443, "t", "f")
        app.fullcontrol.data.PcStore(ApplicationProvider.getApplicationContext<Application>()).save(listOf(pc))
        val v = vm()
        v.status["pc1"] = PcStatus.Online(
            app.fullcontrol.net.AgentInfo("Desktop", "windows", "amd64", "1.12", 93_600, setOf("power", "commands", "screen")),
        )
        v.open(Route.Detail("pc1"))
        show(v, dark)
        return v
    }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun detailClosed() { detailWithOnlinePc(true); shot("detail-1-closed") }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun detailOpen() {
        detailWithOnlinePc(false)
        settle()
        compose.onNodeWithText("Info").performClick()
        compose.onNodeWithText("Power").performClick()
        shot("detail-2-open")
    }
}
