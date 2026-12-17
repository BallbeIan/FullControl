package app.fullcontrol.ui

import androidx.compose.runtime.mutableStateListOf
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.foundation.clickable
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
import androidx.activity.compose.BackHandler
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.platform.LocalView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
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
 * Tap = click, two quick taps = double click, drag up or down = scroll, hold then drag = drag (move a window, select),
 * hold and let go without moving = right click.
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
    // Full screen: just the picture (and the system bars hidden), for when nothing has to be typed. Back leaves it.
    var full by rememberSaveable { mutableStateOf(false) }
    val view = LocalView.current
    DisposableEffect(full) {
        val window = (view.context as? android.app.Activity)?.window
        val controller = window?.let { WindowCompat.getInsetsController(it, view) }
        if (full) {
            controller?.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            controller?.hide(WindowInsetsCompat.Type.systemBars())
        }
        onDispose { controller?.show(WindowInsetsCompat.Type.systemBars()) }
    }
    BackHandler(enabled = full) { full = false }
    // The hint that Back leaves full screen is shown for a moment and then goes, so it never covers part of the PC's screen.
    var hint by remember { mutableStateOf(false) }
    LaunchedEffect(full) {
        hint = full
        if (full) {
            delay(2500)
            hint = false
        }
    }

    // The picture takes all the room that is left, so the typing box and the keys always stay visible above the keyboard.
    Box(Modifier.fillMaxSize().background(Color.Black)) {
        Column(Modifier.fillMaxSize().then(if (full) Modifier else Modifier.statusBarsPadding().navigationBarsPadding().imePadding())) {
            if (!full) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    BackButton(pc.name) { vm.back() }
                    Spacer(Modifier.weight(1f))
                    androidx.compose.material3.TextButton({ full = true }) { Text("Full screen", fontSize = 13.sp) }
                    androidx.compose.material3.TextButton({ showStats = !showStats }) {
                        Text(if (showStats) "Hide speed" else "Speed", fontSize = 13.sp)
                    }
                }
            }
            Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                LiveScreen(vm, pc, showStats = showStats && !full, fullScreen = full, onTapped = { taps++ })
            }
            if (!full) {
                KeyBar(
                    resetTyping = taps,
                    onKey = { key, modifiers -> vm.sendInput(pc, InputEvent.Key(key, modifiers)) },
                    onText = { text -> vm.sendInput(pc, InputEvent.Text(text)) },
                )
            }
        }
        if (hint) {
            Surface(Modifier.align(Alignment.TopCenter).padding(top = 24.dp), shape = CircleShape, color = Color(0xCC303033)) {
                Text("Press Back to leave full screen", Modifier.padding(horizontal = 14.dp, vertical = 6.dp), color = Color.White, fontSize = 13.sp)
            }
        }
    }
}

/** Shows the PC's screen live while the app is in front, and reconnects by itself if the connection drops. */
@Composable
private fun LiveScreen(vm: MainViewModel, pc: Pc, showStats: Boolean, fullScreen: Boolean = false, onTapped: () -> Unit) {
    var frame by remember { mutableStateOf<ImageBitmap?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val speed = remember { SpeedState() }
    var lagNow by remember { mutableLongStateOf(0L) }
    var version by remember { mutableIntStateOf(0) } // bumped when the shared bitmap was drawn on, so the screen redraws

    val tapAt = remember { java.util.concurrent.atomic.AtomicLong(0) } // when the last tap was made, until a picture answers it
    val ackInfo = remember { arrayOfNulls<AgentClient.ScreenStream>(1) }
    // With the readout open, also time the plain network path: a few tiny requests and one 256 KB download.
    LaunchedEffect(pc.id, showStats) {
        if (!showStats) return@LaunchedEffect
        speed.network = "Testing…"
        speed.network = try {
            val r = vm.linkTest(pc)
            "%d ms delay · %.1f Mbit/s (%.1f over %d MB)".format(r.pingMs, r.megabitsPerSecond, r.bigMegabitsPerSecond, r.bigKilobytes / 1024)
        } catch (e: CancellationException) {
            throw e
        } catch (e: AgentError) {
            "Test failed: ${e.message}"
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
                                if (speed.tapChanges.size >= 8) speed.tapChanges.removeAt(1)
                                speed.tapChanges.add("+${arrived - tapped} ms · ${bytes.size / 1024} KB · captured +${capturedAt - tapped} · transit $lag")
                                val first = speed.tapChanges.first().substringBefore(" ms")
                                speed.lastTap = "first change $first ms, last +${arrived - tapped} ms"
                            }
                        }
                        if (now - since >= 1000) {
                            val seconds = (now - since) / 1000.0
                            val acks = ackInfo[0]?.acks
                            acks?.agentStats?.let { raw ->
                                val v = raw.split(';').associate { it.substringBefore('=') to it.substringAfter('=') }
                                speed.pc = "capture ${v["capture"]} · encode ${v["encode"]} · send ${v["write"]} · wait ${v["wait"]} ms"
                            }
                            speed.updates = "%.0f/s · %d KB · %.1f Mbit/s".format(updates / seconds, countedBytes / counted / 1024, countedBytes * 8 / seconds / 1_000_000)
                            speed.connection = when {
                                !picture.live -> "one by one (update the PC)"
                                ackInfo[0]?.acknowledged != true -> "live, PC too old for acks"
                                else -> "live stream"
                            }
                            speed.acks = if (acks == null) "–" else "${acks.ok.get()} ok · ${acks.failed.get()} failed" +
                                (acks.lastError?.let { " ($it)" } ?: "") + " · ${acks.lastMs} ms"
                            speed.delay = "$lagNow ms (worst $worstLag)"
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
                    // The PC may have a new address after a restart: look for it before trying again.
                    if (e is AgentError.Unreachable && vm.relocate(pc)) problem = null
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
            modifier = Modifier.padding(horizontal = if (fullScreen) 0.dp else 8.dp).aspectRatio(picture.width.toFloat() / picture.height)
                .clip(RoundedCornerShape(if (fullScreen) 0.dp else 8.dp))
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
                            speed.tapChanges.clear()
                            speed.lastTap = "waiting for a change…"
                            vm.sendInput(pc, click(it, size))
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
                }
                // Last, so it sees the finger first: after a long press the finger drags instead of scrolling.
                .pointerInput(pc.id) {
                    var start = Offset.Zero
                    var moved = false
                    var last = Offset.Zero
                    fun at(p: Offset) = click(p, size)
                    detectDragGesturesAfterLongPress(
                        onDragStart = {
                            start = it
                            last = it
                            moved = false
                            showRing(it)
                            onTapped()
                        },
                        onDrag = { change, _ ->
                            change.consume()
                            last = change.position
                            val c = at(last)
                            if (!moved) {
                                moved = true
                                val s = at(start)
                                vm.sendInput(pc, InputEvent.Down(s.x, s.y))
                            }
                            vm.sendMove(pc, InputEvent.Move(c.x, c.y))
                            ringAt = change.position
                        },
                        onDragEnd = {
                            if (moved) {
                                // the button comes up where the finger was last seen
                                val u = at(last)
                                vm.sendInput(pc, InputEvent.Up(u.x, u.y))
                            } else {
                                vm.sendInput(pc, click(start, size, button = "right"))
                            }
                        },
                        onDragCancel = { if (moved) at(last).let { vm.sendInput(pc, InputEvent.Up(it.x, it.y)) } },
                    )
                },
        )
        if (showStats) {
            SpeedPanel(speed, Modifier.align(Alignment.BottomCenter).padding(horizontal = 12.dp, vertical = 8.dp))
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

/** What the Speed panel shows. Each field is one short line. */
internal class SpeedState {
    var updates by mutableStateOf("waiting…")
    var delay by mutableStateOf("–")
    var lastTap by mutableStateOf("tap the screen to measure")
    var connection by mutableStateOf("connecting…")
    var acks by mutableStateOf("–")
    var pc by mutableStateOf("–")
    var network by mutableStateOf("Testing…")
    val tapChanges = mutableStateListOf<String>()
}

/**
 * Three lines that matter (how many updates, how late they are, how fast your last tap showed), and a Details section for
 * everything else, closed until asked for.
 */
@Composable
internal fun SpeedPanel(speed: SpeedState, modifier: Modifier = Modifier) {
    var details by rememberSaveable { mutableStateOf(false) }
    Surface(modifier.fillMaxWidth(), shape = RoundedCornerShape(14.dp), color = Color(0xEB1C1C1E)) {
        Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            SpeedRow("Updates", speed.updates)
            SpeedRow("Delay", speed.delay)
            SpeedRow("Last tap", speed.lastTap)
            if (details) {
                Spacer(Modifier.height(4.dp))
                SpeedRow("Connection", speed.connection)
                SpeedRow("Acknowledgements", speed.acks)
                SpeedRow("PC per picture", speed.pc)
                SpeedRow("Network", speed.network)
                if (speed.tapChanges.isNotEmpty()) {
                    Text("Changes after the last tap", color = Color(0xFF8E8E93), fontSize = 11.sp, modifier = Modifier.padding(top = 4.dp))
                    speed.tapChanges.forEach { Text(it, color = Color.White, fontSize = 11.sp) }
                }
            }
            Text(
                if (details) "Less" else "Details",
                color = Hue.accent, fontSize = 12.sp, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(top = 2.dp).clickable { details = !details },
            )
        }
    }
}

@Composable
private fun SpeedRow(label: String, value: String) {
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
        Text(label, color = Color(0xFF8E8E93), fontSize = 12.sp)
        Text(value, color = Color.White, fontSize = 12.sp, textAlign = TextAlign.End, modifier = Modifier.padding(start = 12.dp))
    }
}
