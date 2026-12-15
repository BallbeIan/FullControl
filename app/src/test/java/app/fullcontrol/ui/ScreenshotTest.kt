package app.fullcontrol.ui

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
    fun homeDemoLight() { val v = vm(); v.addDemoPcs(); show(v, false); shot("home-demo-light") }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun homeDemoDark() { val v = vm(); v.addDemoPcs(); show(v, true); shot("home-demo-dark") }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun addStages() {
        val v = vm(); v.open(Route.Add); show(v, false); shot("add-1-address")
        v.editAdd { it.copy(stage = AddStage.ConfirmCertificate, fingerprint = "44df7cdf01819fe514893c8d1dce117e94e7a6c1d11220b15697c31156da9484") }
        shot("add-2-confirm")
        v.editAdd { it.copy(stage = AddStage.Token) }
        shot("add-3-token")
    }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h1700dp-xxhdpi")
    fun detailOnlineLight() { val v = vm(); v.addDemoPcs(); v.open(Route.Detail("demo-1")); show(v, false); shot("detail-online-light") }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h1700dp-xxhdpi")
    fun detailOnlineDark() { val v = vm(); v.addDemoPcs(); v.open(Route.Detail("demo-1")); show(v, true); shot("detail-online-dark") }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h1700dp-xxhdpi")
    fun detailOffline() { val v = vm(); v.addDemoPcs(); v.open(Route.Detail("demo-3")); show(v, false); shot("detail-offline") }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun commands() {
        val v = vm(); v.addDemoPcs(); v.open(Route.Detail("demo-1")); v.open(Route.Commands("demo-1", "ipconfig")); show(v, false)
        shot("commands")
    }

    @Test @Config(sdk = [34], qualifiers = "w412dp-h915dp-xxhdpi")
    fun screenView() { val v = vm(); v.addDemoPcs(); v.open(Route.Screen("demo-1")); show(v, true); shot("screen-view") }
}
