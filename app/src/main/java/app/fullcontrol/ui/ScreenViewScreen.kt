package app.fullcontrol.ui

import android.graphics.BitmapFactory
import android.os.SystemClock
import androidx.compose.foundation.Image
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.IntSize
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import app.fullcontrol.control.InputEvent
import app.fullcontrol.data.Pc
import app.fullcontrol.net.AgentError
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlin.math.abs
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.LocalTime
import java.time.format.DateTimeFormatter

/**
 * The PC's screen, with touch control. Real PCs send a stream of JPEG pictures; demo PCs show a drawn desktop.
 * Tap = click, double tap = double click, long press = right click, drag up or down = scroll.
 */
@Composable
fun ScreenViewScreen(vm: MainViewModel, pcId: String) {
    val pc = vm.pc(pcId)
    if (pc == null) {
        LaunchedEffect(Unit) { vm.back() }
        return
    }

    Column(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding().imePadding()) {
        BackButton(pc.name) { vm.back() }
        Text(
            "Screen of ${pc.name}", Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
            style = androidx.compose.material3.MaterialTheme.typography.titleLarge, color = Color.White,
        )
        if (pc.demo) {
            Box(Modifier.fillMaxWidth().padding(12.dp).aspectRatio(16f / 9f)) {
                DemoDesktop { x, y -> vm.say("Clicked at ${(x * 100).toInt()}%, ${(y * 100).toInt()}%") }
            }
            Hint("Tap the screen to click. This is a demo picture, not a live view.")
        } else {
            LiveScreen(vm, pc)
        }
        KeyBar(
            onKey = { key, modifiers ->
                if (pc.demo) vm.say("Pressed ${(modifiers + key).joinToString("+")}")
                else vm.sendInput(pc, InputEvent.Key(key, modifiers))
            },
            onText = { text ->
                if (pc.demo) vm.say("Typed “$text”") else vm.sendInput(pc, InputEvent.Text(text))
            },
        )
    }
}

@Composable
private fun Hint(text: String) =
    Text(text, Modifier.padding(horizontal = 20.dp), color = Color(0xFF8E8E93), fontSize = 13.sp)

/** Fetches one picture after another while the screen is showing (and the app is in front). */
@Composable
private fun LiveScreen(vm: MainViewModel, pc: Pc) {
    var frame by remember { mutableStateOf<ImageBitmap?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle

    LaunchedEffect(pc.id) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                val started = SystemClock.elapsedRealtime()
                try {
                    val bytes = vm.fetchFrame(pc, FRAME_WIDTH)
                    val bitmap = withContext(Dispatchers.Default) { BitmapFactory.decodeByteArray(bytes, 0, bytes.size) }
                    if (bitmap != null) {
                        frame = bitmap.asImageBitmap()
                        problem = null
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: AgentError) {
                    problem = e.message ?: "Lost the picture"
                    delay(1000)
                }
                // At most about 10 pictures a second, so the PC and the network aren't flooded.
                delay((MIN_FRAME_MS - (SystemClock.elapsedRealtime() - started)).coerceAtLeast(10))
            }
        }
    }

    val picture = frame
    if (picture == null) {
        Box(Modifier.fillMaxWidth().padding(12.dp).aspectRatio(16f / 9f).clip(RoundedCornerShape(10.dp)).background(Color(0xFF1C1C1E)), Alignment.Center) {
            Text(problem ?: "Connecting to the screen…", color = Color(0xFF8E8E93), modifier = Modifier.padding(24.dp))
        }
        return
    }
    val step = with(LocalDensity.current) { 36.dp.toPx() }
    Image(
        picture, contentDescription = "The PC's screen", contentScale = ContentScale.FillBounds,
        modifier = Modifier.fillMaxWidth().padding(12.dp).aspectRatio(picture.width.toFloat() / picture.height)
            .clip(RoundedCornerShape(10.dp))
            .pointerInput(pc.id) {
                detectTapGestures(
                    onTap = { vm.sendInput(pc, click(it, size)) },
                    onDoubleTap = { vm.sendInput(pc, click(it, size, double = true)) },
                    onLongPress = { vm.sendInput(pc, click(it, size, button = "right")) },
                )
            }
            .pointerInput(pc.id) {
                var carried = 0f
                detectVerticalDragGestures(onDragStart = { carried = 0f }) { _, dragAmount ->
                    carried += dragAmount
                    while (abs(carried) >= step) {
                        // Dragging the finger up pulls the page up, which is scrolling down.
                        vm.sendInput(pc, InputEvent.Scroll(if (carried < 0) 1 else -1))
                        carried -= if (carried < 0) -step else step
                    }
                }
            },
    )
    Hint(problem ?: "Tap to click, double tap, hold for right click, drag to scroll.")
}

private const val FRAME_WIDTH = 1280
private const val MIN_FRAME_MS = 100L

private fun click(at: Offset, size: IntSize, button: String = "left", double: Boolean = false) =
    InputEvent.Click(
        (at.x / size.width).coerceIn(0f, 1f), (at.y / size.height).coerceIn(0f, 1f), button, double,
    )

/** Special keys, shortcuts and a box for typing text on the PC. */
@Composable
private fun KeyBar(onKey: (String, List<String>) -> Unit, onText: (String) -> Unit) {
    var text by rememberSaveable { mutableStateOf("") }
    val rows = listOf(
        listOf("Esc" to ("esc" to emptyList<String>()), "Tab" to ("tab" to emptyList()), "Win" to ("win" to emptyList()),
            "Backspace" to ("backspace" to emptyList()), "Enter" to ("enter" to emptyList())),
        listOf("←" to ("left" to emptyList<String>()), "↑" to ("up" to emptyList()), "↓" to ("down" to emptyList()), "→" to ("right" to emptyList()),
            "Del" to ("delete" to emptyList())),
        listOf("Ctrl+C" to ("c" to listOf("ctrl")), "Ctrl+V" to ("v" to listOf("ctrl")), "Ctrl+A" to ("a" to listOf("ctrl")),
            "Alt+Tab" to ("tab" to listOf("alt")), "Alt+F4" to ("f4" to listOf("alt"))),
    )
    Column(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        rows.forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                row.forEach { (label, press) ->
                    OutlinedButton(
                        { onKey(press.first, press.second) }, Modifier.weight(1f).height(38.dp),
                        contentPadding = PaddingValues(0.dp),
                    ) { Text(label, fontSize = 12.sp, maxLines = 1) }
                }
            }
        }
        Surface(shape = RoundedCornerShape(14.dp), color = Color(0xFF1C1C1E)) {
            Field(
                text, { text = it }, "Type on the PC",
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                keyboardActions = KeyboardActions(onSend = {
                    if (text.isNotEmpty()) onText(text)
                    text = ""
                }),
            )
        }
    }
}

@Composable
private fun DemoDesktop(onTap: (Float, Float) -> Unit) {
    val ripple = remember { Animatable(1f) }
    var at by remember { mutableStateOf(Offset.Zero) }
    val scope = rememberCoroutineScope()
    val clock = remember { LocalTime.now().format(DateTimeFormatter.ofPattern("HH:mm")) }

    Box(
        Modifier.fillMaxSize().clip(RoundedCornerShape(10.dp)).pointerInput(Unit) {
            detectTapGestures { o ->
                at = o
                onTap(o.x / size.width, o.y / size.height)
                scope.launch {
                    ripple.snapTo(0f)
                    ripple.animateTo(1f, tween(500))
                }
            }
        },
    ) {
        Canvas(Modifier.fillMaxSize()) {
            val w = size.width
            val h = size.height
            drawRect(Brush.linearGradient(listOf(Color(0xFF0B1F5C), Color(0xFF2F6FE4), Color(0xFF8FC1FF)), Offset.Zero, Offset(w, h)))
            // a light window with a title bar and some text lines
            val radius = CornerRadius(6.dp.toPx())
            drawRoundRect(Color(0xFFF2F2F7), Offset(w * 0.10f, h * 0.10f), Size(w * 0.56f, h * 0.64f), radius)
            drawRoundRect(Color(0xFFD1D1D6), Offset(w * 0.10f, h * 0.10f), Size(w * 0.56f, h * 0.09f), radius)
            repeat(6) { i ->
                drawRoundRect(
                    Color(0xFFC7C7CC), Offset(w * 0.13f, h * (0.24f + i * 0.08f)),
                    Size(w * (if (i % 3 == 2) 0.30f else 0.46f), h * 0.03f), CornerRadius(3.dp.toPx()),
                )
            }
            // a dark terminal window on top
            drawRoundRect(Color(0xFF1C1C1E), Offset(w * 0.44f, h * 0.34f), Size(w * 0.46f, h * 0.48f), radius)
            repeat(4) { i ->
                drawRoundRect(
                    Color(0xFF4ADE80), Offset(w * 0.47f, h * (0.40f + i * 0.08f)),
                    Size(w * (0.12f + 0.07f * ((i * 5) % 4)), h * 0.025f), CornerRadius(3.dp.toPx()),
                )
            }
            // taskbar
            val barTop = h * 0.91f
            drawRect(Color(0xE61C1C1E), Offset(0f, barTop), Size(w, h - barTop))
            val sq = (h - barTop) * 0.28f
            val x0 = w / 2 - sq - 1.dp.toPx()
            val y0 = barTop + (h - barTop) / 2 - sq - 1.dp.toPx()
            for (i in 0..1) for (j in 0..1) drawRect(Color(0xFF4DA3FF), Offset(x0 + i * (sq + 2.dp.toPx()), y0 + j * (sq + 2.dp.toPx())), Size(sq, sq))
            if (ripple.value < 1f) {
                drawCircle(
                    Color.White.copy(alpha = 0.7f * (1f - ripple.value)),
                    radius = 10.dp.toPx() + 34.dp.toPx() * ripple.value, center = at, style = Stroke(3.dp.toPx()),
                )
            }
        }
        Text(
            clock, Modifier.align(Alignment.BottomEnd).padding(end = 10.dp, bottom = 3.dp),
            color = Color.White, fontSize = 10.sp,
        )
    }
}

/** A short message that slides up at the bottom, then disappears by itself. */
@Composable
fun ToastHost(message: String?, onDone: () -> Unit, modifier: Modifier = Modifier) {
    val last = remember { arrayOf("") }
    if (message != null) last[0] = message
    LaunchedEffect(message) {
        if (message != null) {
            delay(2500)
            onDone()
        }
    }
    AnimatedVisibility(message != null, modifier, enter = fadeIn() + slideInVertically { it }, exit = fadeOut()) {
        Surface(shape = CircleShape, color = Color(0xE6303033)) {
            Text(last[0], Modifier.padding(horizontal = 20.dp, vertical = 12.dp), color = Color.White, fontSize = 15.sp)
        }
    }
}
