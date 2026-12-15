package app.fullcontrol.ui

import app.fullcontrol.net.AgentClient
import app.fullcontrol.net.FrameAssembler
import android.os.SystemClock
import androidx.compose.foundation.layout.Spacer
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import app.fullcontrol.net.FrameProtocol
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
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
 * The PC's screen, with touch control. The PC sends a stream of JPEG pictures.
 * Tap = click, double tap = double click, long press = right click, drag up or down = scroll.
 */
@Composable
fun ScreenViewScreen(vm: MainViewModel, pcId: String) {
    val pc = vm.pc(pcId)
    if (pc == null) {
        LaunchedEffect(Unit) { vm.back() }
        return
    }
    // Tapping the screen moves the PC's text cursor somewhere else, so what was typed so far no longer matches the box.
    var taps by remember { mutableIntStateOf(0) }
    var showStats by rememberSaveable { mutableStateOf(false) }

    // The picture takes all the room that is left, so the typing box and the keys always stay visible above the keyboard.
    Column(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding().imePadding()) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            BackButton(pc.name) { vm.back() }
            Spacer(Modifier.weight(1f))
            androidx.compose.material3.TextButton({ showStats = !showStats }) {
                Text(if (showStats) "Hide speed" else "Speed", fontSize = 13.sp)
            }
        }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
            LiveScreen(vm, pc, showStats = showStats, onTapped = { taps++ })
        }
        KeyBar(
            resetTyping = taps,
            onKey = { key, modifiers -> vm.sendInput(pc, InputEvent.Key(key, modifiers)) },
            onText = { text -> vm.sendInput(pc, InputEvent.Text(text)) },
        )
    }
}

/** Shows the PC's screen live while the app is in front, and reconnects by itself if the connection drops. */
@Composable
private fun LiveScreen(vm: MainViewModel, pc: Pc, showStats: Boolean, onTapped: () -> Unit) {
    var frame by remember { mutableStateOf<ImageBitmap?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var stats by remember { mutableStateOf("Waiting for pictures…") }
    var lagLine by remember { mutableStateOf("Delay after capture: measuring…") }
    var lagNow by remember { mutableLongStateOf(0L) }
    var pcSays by remember { mutableStateOf("PC: no report yet") }
    var reaction by remember { mutableStateOf("Tap the screen to measure the delay") }
    var version by remember { mutableIntStateOf(0) } // bumped when the shared bitmap was drawn on, so the screen redraws
    val changesAfterTap = remember { mutableListOf<String>() }
    val tapAt = remember { java.util.concurrent.atomic.AtomicLong(0) } // when the last tap was made, until a picture answers it
    val ackInfo = remember { arrayOfNulls<AgentClient.ScreenStream>(1) }
    var link by remember { mutableStateOf("Testing the connection…") }
    // With the readout open, also time the plain network path: a few tiny requests and one 256 KB download.
    LaunchedEffect(pc.id, showStats) {
        if (!showStats) return@LaunchedEffect
        link = "Testing the connection…"
        link = try {
            val r = vm.linkTest(pc)
            "Network: delay %d ms · download %.1f Mbit/s (%d KB), %.1f Mbit/s over a longer one (%d MB)".format(
                r.pingMs, r.megabitsPerSecond, r.downloadKilobytes, r.bigMegabitsPerSecond, r.bigKilobytes / 1024,
            )
        } catch (e: CancellationException) {
            throw e
        } catch (e: AgentError) {
            "Network test failed: ${e.message}"
        }
    }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // Ask for about as many pixels as the phone's screen is wide: more would only cost time.
    val width = (LocalConfiguration.current.screenWidthDp * LocalDensity.current.density).toInt().coerceIn(640, 1920)

    LaunchedEffect(pc.id, width) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                try {
                    // Speed readout (the "Speed" button): messages that arrived each second (partial updates count, and a
                    // still screen sends only a heartbeat every 2 s), how big they were, how acknowledgements went, and
                    // the delay from your last tap until a picture that changed arrived.
                    var counted = 0
                    var updates = 0
                    var countedBytes = 0L
                    var since = SystemClock.elapsedRealtime()
                    val assembler = FrameAssembler() // new per connection: the first message is always a whole picture
                    val opened = SystemClock.elapsedRealtime()
                    var baseline = Long.MAX_VALUE // the smallest arrival-minus-capture seen: the clocks differ, but growth above it is delay
                    var worstLag = 0L
                    vm.screenFrames(pc, width) { ackInfo[0] = it }.collect { picture ->
                        val arrived = SystemClock.elapsedRealtime()
                        var bytes = picture.bytes
                        var lag = 0L
                        var capturedAt = arrived
                        if (FrameProtocol.isStamped(bytes)) {
                            val raw = (arrived - opened) - FrameProtocol.stampMillis(bytes)
                            baseline = minOf(baseline, raw)
                            lag = raw - baseline
                            capturedAt = opened + FrameProtocol.stampMillis(bytes) + baseline
                            bytes = bytes.copyOfRange(8, bytes.size)
                            worstLag = maxOf(worstLag, lag)
                            lagNow = lag
                        }
                        counted++
                        countedBytes += bytes.size
                        val shot = withContext(Dispatchers.Default) { if (assembler.apply(bytes)) assembler.snapshot() else null }
                        val now = SystemClock.elapsedRealtime()
                        if (shot != null) {
                            updates++
                            frame = shot.asImageBitmap()
                            version++
                            problem = null
                            // Every change in the 4 seconds after a tap, with when it arrived and how big it was.
                            val tapped = tapAt.get()
                            if (tapped != 0L && now - tapped in 20..4000) {
                                if (changesAfterTap.size >= 10) changesAfterTap.removeAt(1)
                                changesAfterTap.add("+${arrived - tapped} ms (${bytes.size / 1024} KB, captured +${capturedAt - tapped}, in transit/queue $lag)")
                                reaction = "After the tap: " + changesAfterTap.joinToString(", ")
                            }
                        }
                        if (now - since >= 1000) {
                            val seconds = (now - since) / 1000.0
                            val acks = ackInfo[0]?.acks
                            acks?.agentStats?.let { raw ->
                                val v = raw.split(';').associate { it.substringBefore('=') to it.substringAfter('=') }
                                pcSays = "PC per picture: capture ${v["capture"]} ms · encode ${v["encode"]} ms · send ${v["write"]} ms · waited for acknowledgements ${v["wait"]} ms"
                            }
                            stats = "%.1f messages/s (%.1f changed the picture) · %d KB each · %.2f Mbit/s · %s".format(
                                counted / seconds, updates / seconds, countedBytes / counted / 1024, countedBytes * 8 / seconds / 1_000_000,
                                if (!picture.live) "one by one (update the agent on the PC)"
                                else if (ackInfo[0]?.acknowledged != true) "live stream, agent too old for acknowledgements"
                                else "live stream, acknowledgements ${acks?.ok?.get()} ok / ${acks?.failed?.get()} failed" +
                                    (acks?.lastError?.let { " ($it)" } ?: "") + ", last took ${acks?.lastMs} ms",
                            )
                            lagLine = "Delay after capture (PC → phone, beyond the quickest seen): now $lagNow ms, worst this second $worstLag ms"
                            worstLag = 0
                            counted = 0
                            updates = 0
                            countedBytes = 0
                            since = now
                        }
                    }
                    delay(500) // the PC ended the stream: connect again
                } catch (e: CancellationException) {
                    throw e
                } catch (e: AgentError) {
                    problem = e.message ?: "Lost the picture"
                    delay(1000)
                }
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

    // A ring at the fingertip right away, so a tap feels instant even before the PC's screen has changed.
    val ring = remember { Animatable(1f) }
    var ringAt by remember { mutableStateOf(Offset.Zero) }
    val scope = rememberCoroutineScope()
    fun showRing(at: Offset) {
        ringAt = at
        scope.launch {
            ring.snapTo(0f)
            ring.animateTo(1f, tween(350))
        }
    }
    val step = with(LocalDensity.current) { 36.dp.toPx() }
    Box {
        // Drawn by hand: partial updates change the one bitmap in place, and reading `version` here makes this redraw when they do.
        Box(
            modifier = Modifier.padding(horizontal = 8.dp).aspectRatio(picture.width.toFloat() / picture.height)
                .clip(RoundedCornerShape(8.dp))
                .semantics { contentDescription = "The PC's screen" }
                .drawWithContent {
                    if (version < 0) return@drawWithContent // only reads the state, so that a change redraws
                    drawImage(picture, dstSize = IntSize(size.width.toInt(), size.height.toInt()))
                    if (ring.value < 1f) {
                        drawCircle(
                            Color.White.copy(alpha = 0.8f * (1f - ring.value)),
                            radius = 8.dp.toPx() + 28.dp.toPx() * ring.value, center = ringAt, style = Stroke(3.dp.toPx()),
                        )
                    }
                }
                .pointerInput(pc.id) {
                    // No onDoubleTap on purpose: having one makes Compose wait about 300 ms after every tap to see if a
                    // second one follows. Two quick taps are two clicks, which Windows itself treats as a double click.
                    detectTapGestures(
                        onTap = {
                            showRing(it)
                            onTapped()
                            tapAt.set(SystemClock.elapsedRealtime())
                            changesAfterTap.clear()
                            reaction = "After the tap: nothing yet"
                            vm.sendInput(pc, click(it, size))
                        },
                        onLongPress = {
                            showRing(it)
                            onTapped()
                            vm.sendInput(pc, click(it, size, button = "right"))
                        },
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
        if (showStats) {
            Surface(Modifier.align(Alignment.BottomCenter).padding(bottom = 8.dp), shape = CircleShape, color = Color(0xE6303033)) {
                Text(stats + "\n" + lagLine + "\n" + pcSays + "\n" + reaction + "\n" + link, Modifier.padding(horizontal = 14.dp, vertical = 6.dp), color = Color.White, fontSize = 12.sp)
            }
        }
        problem?.let {
            Surface(Modifier.align(Alignment.TopCenter).padding(top = 8.dp), shape = CircleShape, color = Color(0xE6303033)) {
                Text(it, Modifier.padding(horizontal = 14.dp, vertical = 6.dp), color = Color.White, fontSize = 13.sp)
            }
        }
    }
}

private fun click(at: Offset, size: IntSize, button: String = "left", double: Boolean = false) =
    InputEvent.Click(
        (at.x / size.width).coerceIn(0f, 1f), (at.y / size.height).coerceIn(0f, 1f), button, double,
    )

/** Three rows of keys and shortcuts, and a box whose text goes to the PC as it is typed. */
@Composable
private fun KeyBar(resetTyping: Int, onKey: (String, List<String>) -> Unit, onText: (String) -> Unit) {
    // What the PC has been sent so far: every change to the box is sent as it happens (just the difference).
    var typed by remember { mutableStateOf("") }
    LaunchedEffect(resetTyping) { typed = "" }
    val rows = listOf(
        listOf("Esc" to ("esc" to emptyList<String>()), "Tab" to ("tab" to emptyList()), "Win" to ("win" to emptyList()),
            "Backspace" to ("backspace" to emptyList()), "Enter" to ("enter" to emptyList())),
        listOf("←" to ("left" to emptyList<String>()), "↑" to ("up" to emptyList()), "↓" to ("down" to emptyList()), "→" to ("right" to emptyList()),
            "Del" to ("delete" to emptyList())),
        listOf("Ctrl+C" to ("c" to listOf("ctrl")), "Ctrl+V" to ("v" to listOf("ctrl")), "Alt+Tab" to ("tab" to listOf("alt")),
            "Win+R" to ("r" to listOf("win"))),
    )
    Column(Modifier.padding(horizontal = 8.dp, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        rows.forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                row.forEach { (label, press) ->
                    OutlinedButton(
                        { onKey(press.first, press.second) }, Modifier.weight(1f).height(36.dp),
                        contentPadding = PaddingValues(0.dp),
                    ) { Text(label, fontSize = 12.sp, maxLines = 1) }
                }
            }
        }
        Surface(shape = RoundedCornerShape(14.dp), color = Color(0xFF1C1C1E)) {
            Field(
                typed,
                { now ->
                    val change = typingDiff(typed, now)
                    if (change.isNotEmpty()) onText(change)
                    typed = now
                },
                "Type here: it appears on the PC",
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send, autoCorrectEnabled = false),
                keyboardActions = KeyboardActions(onSend = {
                    onText("\n")
                    typed = ""
                }),
            )
        }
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
