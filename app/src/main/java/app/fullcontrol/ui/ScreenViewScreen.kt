package app.fullcontrol.ui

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

/** Shows the PC's screen. For now the picture is a made-up desktop (demo PCs only); taps and typing are just acknowledged. */
@Composable
fun ScreenViewScreen(vm: MainViewModel, pcId: String) {
    val pc = vm.pc(pcId)
    if (pc == null) {
        LaunchedEffect(Unit) { vm.back() }
        return
    }
    var text by rememberSaveable { mutableStateOf("") }
    val keys = listOf("Esc", "Enter", "Backspace", "Tab")

    Column(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding()) {
        BackButton(pc.name) { vm.back() }
        Text(
            "Screen of ${pc.name}", Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
            style = androidx.compose.material3.MaterialTheme.typography.titleLarge, color = Color.White,
        )
        Box(Modifier.fillMaxWidth().padding(12.dp).aspectRatio(16f / 9f)) {
            DemoDesktop { x, y -> vm.say("Clicked at ${(x * 100).toInt()}%, ${(y * 100).toInt()}%") }
        }
        Text(
            "Tap the screen to click. This is a demo picture, not a live view.",
            Modifier.padding(horizontal = 20.dp), color = Color(0xFF8E8E93), fontSize = 13.sp,
        )

        Row(Modifier.padding(horizontal = 12.dp, vertical = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            keys.forEach { key ->
                OutlinedButton({ vm.say("Pressed $key") }, Modifier.weight(1f), contentPadding = androidx.compose.foundation.layout.PaddingValues(0.dp)) {
                    Text(key, fontSize = 13.sp)
                }
            }
        }
        Surface(Modifier.padding(horizontal = 12.dp), shape = RoundedCornerShape(14.dp), color = Color(0xFF1C1C1E)) {
            Field(
                text, { text = it }, "Type on the PC",
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                keyboardActions = KeyboardActions(onSend = {
                    if (text.isNotEmpty()) vm.say("Typed “$text”")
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
