package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"log"
	"math"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// streamHandler serves GET /screen/stream?width=1280&quality=60&fps=30: pictures of the screen, one after another, on
// a single connection. Each picture is a 4-byte big-endian length followed by that many bytes of JPEG.
//
// Asking for one picture per request (GET /screen) costs a full round trip each time and leaves the PC idle while the
// last picture travels. Here the PC keeps capturing while the previous picture is being sent; if the phone or the network
// is slower than the PC, pictures that were not sent in time are dropped, so what arrives is always the newest. A picture
// identical to the last one is not sent again (a still screen costs almost nothing), except once every two seconds so the
// phone can tell the connection is alive.
//
// Flow control: with `ack=1` the phone tells the PC how many pictures it has received (POST /screen/ack?id=...&n=...,
// the id comes from the X-Stream-Id header), and the PC never has more than `window` (default 2) pictures sent but not yet
// acknowledged. Without this, pictures a slow link can't carry pile up in buffers on the way (the socket, the link between
// the service and its helper, the network) and the phone shows what the screen looked like many seconds ago. With it the
// delay is bounded by a few pictures however slow the link is. Without `ack=1` (app 1.1) there is no such limit.
// streamSlots limits how many screen streams are open at once. Each captures and encodes the screen continuously.
var streamSlots = make(chan struct{}, 6)

func streamHandler(src screenSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "use GET", http.StatusMethodNotAllowed)
			return
		}
		if !src.Supported() {
			http.Error(w, "screen view is not supported on this PC", http.StatusNotImplemented)
			return
		}
		select {
		case streamSlots <- struct{}{}:
			defer func() { <-streamSlots }()
		default:
			http.Error(w, "too many screen streams are open", http.StatusTooManyRequests)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming is not possible here", http.StatusInternalServerError)
			return
		}
		width := intParam(r, "width", 1280, 160, 3840)
		quality := intParam(r, "quality", 60, 10, 95)
		fps := intParam(r, "fps", 30, 1, 60)
		var flow *streamFlow
		if r.URL.Query().Get("ack") == "1" {
			flow = newStreamFlow(int64(intParam(r, "window", 8, 1, 30)))
			flow.fixed = r.URL.Query().Get("adapt") != "1" // shrinking pictures is opt-in: quality stays as asked for
			defer flow.close()
			w.Header().Set("X-Stream-Id", flow.id)
		}

		// The first picture is taken before any reply is sent, so a PC with nothing to show answers with an error.
		first, err := src.Capture(width)
		if err != nil {
			http.Error(w, "could not capture the screen: "+err.Error(), http.StatusServiceUnavailable)
			return
		}

		ctx, stop := context.WithCancel(r.Context())
		defer stop()
		frames := make(chan []byte, 1)
		stats := &streamStats{stamp: r.URL.Query().Get("stamp") == "1", start: time.Now()}
		go func() {
			// However the producer stops (capture kept failing, encoding failed, even a panic), end the stream, so the phone
			// reconnects at once instead of waiting in silence until its own timeout.
			defer stop()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("screen stream: the picture maker crashed: %v\n%s", r, debug.Stack())
				}
			}()
			produceFrames(ctx, src, first, r.URL.Query().Get("tiles") == "1", width, quality, time.Second/time.Duration(fps), frames, stats, flow)
			log.Print("screen stream: the picture maker stopped, ending the stream")
		}()

		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		control := http.NewResponseController(w)
		started := time.Now()
		sent := 0
		for {
			select {
			case <-ctx.Done():
				stats.log(sent, time.Since(started), flow)
				return
			case jpegBytes := <-frames:
				if flow != nil {
					// Counted as sent BEFORE it is written: the phone can acknowledge a picture the moment it has read it, which can be
					// before the write call returns, and an acknowledgement for a picture not yet counted would be thrown away.
					n := flow.sent.Load() + 1
					flow.sentAt[n%int64(len(flow.sentAt))].Store(time.Now().UnixNano())
					flow.cumBytes[n%int64(len(flow.cumBytes))].Store(flow.totalBytes.Add(int64(len(jpegBytes) + 4)))
					flow.sent.Add(1)
					flow.unqueued(len(jpegBytes))
				}
				writeStart := time.Now()
				control.SetWriteDeadline(time.Now().Add(10 * time.Second)) // a stuck phone must not hold the stream for ever
				var head [4]byte
				binary.BigEndian.PutUint32(head[:], uint32(len(jpegBytes)))
				if _, err := w.Write(head[:]); err != nil {
					stats.log(sent, time.Since(started), flow)
					return
				}
				if _, err := w.Write(jpegBytes); err != nil {
					stats.log(sent, time.Since(started), flow)
					return
				}
				flusher.Flush()
				took := time.Since(writeStart)
				if flow != nil {
					flow.note(statWrite, took)
				}
				stats.writes++
				stats.writeTotal += took
				stats.writeWorst = max(stats.writeWorst, took)
				stats.bytesWritten += int64(len(jpegBytes))
				if took > 2*time.Second {
					log.Printf("screen stream: a %d KB picture took %.1f s to send (the network between the PC and the phone is slow, or the phone is not reading)", len(jpegBytes)/1024, took.Seconds())
				}
				sent++
			}
		}
	})
}

// streamStats remembers how long capturing and encoding take, for the log: that is what decides how smooth the view is.
type streamStats struct {
	// stamp (stamp=1): every message is prefixed "FCT2" + u32 milliseconds since the stream began, taken when the picture was
	// captured. The phone compares that with when the message arrived (the clocks never need to agree: only changes in the
	// difference matter) to tell a slow PC from a slow network from a slow phone.
	stamp bool
	start time.Time

	frames          int
	capture, encode time.Duration
	writes          int
	writeTotal      time.Duration // time spent handing pictures to the network (long means the link or the phone is slow)
	writeWorst      time.Duration
	bytesWritten    int64
}

func (s *streamStats) log(sent int, took time.Duration, flow *streamFlow) {
	if s.frames == 0 || took < time.Second {
		return
	}
	extra := ""
	if flow != nil {
		extra = fmt.Sprintf("; the link was too slow for full-size pictures %d times, final quality level %.2f", flow.slow.Load(), flow.currentLevel())
	}
	if s.writes > 0 {
		extra += fmt.Sprintf("; sending to the network: %d KB a picture, %d ms on average, %d ms at worst",
			s.bytesWritten/int64(s.writes)/1024, (s.writeTotal / time.Duration(s.writes)).Milliseconds(), s.writeWorst.Milliseconds())
	}
	log.Printf("screen stream ended: %d pictures sent in %.1fs (%.1f a second); per picture: capture %d ms, encode %d ms%s",
		sent, took.Seconds(), float64(sent)/took.Seconds(), (s.capture / time.Duration(s.frames)).Milliseconds(), (s.encode / time.Duration(s.frames)).Milliseconds(), extra)
}

var crcTable = crc32.MakeTable(crc32.Castagnoli) // uses the CPU's own checksum instruction

func produceFrames(ctx context.Context, src screenSource, first *image.RGBA, tiles bool, width, quality int, interval time.Duration, out chan []byte, stats *streamStats, flow *streamFlow) {
	var buf bytes.Buffer
	var sentImg *image.RGBA // tiles mode: the picture the phone has now
	var lastSum uint32
	var lastSent time.Time
	haveLast := false
	img := first
	failures := 0
	for ctx.Err() == nil {
		if flow != nil {
			waitStart := time.Now()
			if !flow.waitForRoom(ctx) {
				return
			}
			flow.note(statWait, time.Since(waitStart))
		}
		for tiles && len(out) > 0 && ctx.Err() == nil { // never skip a packet: the next one builds on it
			sleepCtx(ctx, 4*time.Millisecond)
		}
		began := time.Now()
		useWidth, useQuality := width, quality
		if flow != nil {
			useWidth, useQuality = flow.shaped(width, quality)
		}
		if img == nil {
			captured, err := src.Capture(useWidth)
			stats.capture += time.Since(began)
			if err != nil { // e.g. a switch of desktop (the lock screen): try again shortly, give up after a while
				if failures++; failures > 20 {
					return
				}
				sleepCtx(ctx, 500*time.Millisecond)
				continue
			}
			failures = 0
			img = captured
		} else {
			stats.capture += time.Since(began)
		}
		if img.Bounds().Dx() > useWidth {
			img = scaleTo(img, useWidth)
		}
		encodeStart := time.Now()
		var data []byte
		var sum uint32
		if tiles {
			var packet []byte
			var err error
			switch {
			case sentImg == nil || sentImg.Bounds() != img.Bounds():
				packet, err = wholeJPEG(&buf, img, useQuality)
			default:
				rect, changed := changedRect(sentImg, img)
				switch {
				case !changed && time.Since(lastSent) < 2*time.Second:
					img = nil
					sleepCtx(ctx, max(interval-time.Since(began), 8*time.Millisecond))
					continue
				case !changed:
					packet, err = tilePacket(img, image.Rectangle{}, useQuality) // heartbeat
				case float64(rect.Dx()*rect.Dy()) > wholeShare*float64(img.Bounds().Dx()*img.Bounds().Dy()):
					packet, err = wholeJPEG(&buf, img, useQuality)
				default:
					packet, err = tilePacket(img, rect, useQuality)
				}
			}
			if err != nil {
				return
			}
			sentImg = copyImage(sentImg, img)
			data = packet
		} else {
			sum = crc32.Checksum(img.Pix, crcTable)
			if haveLast && sum == lastSum && time.Since(lastSent) < 2*time.Second {
				img = nil
				sleepCtx(ctx, max(interval-time.Since(began), 15*time.Millisecond))
				continue
			}
			packet, err := wholeJPEG(&buf, img, useQuality)
			if err != nil {
				return
			}
			data = packet
		}
		if stats.stamp {
			data = withStamp(data, began.Sub(stats.start))
		}
		stats.encode += time.Since(encodeStart)
		if flow != nil {
			flow.note(statEncode, time.Since(encodeStart))
			flow.note(statCapture, encodeStart.Sub(began))
		}
		stats.frames++
		if tiles { // every packet matters: wait for the sender rather than replace it
			if flow != nil {
				flow.enqueued(len(data))
			}
			select {
			case out <- data:
			case <-ctx.Done():
				return
			}
		} else {
			// Keep only the newest picture waiting: if the previous one has not gone out yet, it is stale, so drop it.
			if flow != nil {
				flow.enqueued(len(data))
			}
			select {
			case out <- data:
			default:
				select {
				case old := <-out:
					if flow != nil {
						flow.unqueued(len(old))
					}
				default:
				}
				out <- data
			}
		}
		lastSum, lastSent, haveLast = sum, time.Now(), true
		img = nil
		sleepCtx(ctx, interval-time.Since(began))
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// streamFlow is the acknowledgement bookkeeping of one stream, see streamHandler.
type streamFlow struct {
	id       string
	window   int64
	sent     atomic.Int64 // pictures written to the connection
	acked    atomic.Int64 // pictures the phone says it has received
	progress atomic.Int64 // when the window last opened or an acknowledgement last arrived (unix nanoseconds)

	// Adapting to the link: how long each picture took from being sent to being acknowledged. If that is long, the link
	// can't carry pictures this big, so they are made smaller (quality and size); if it is short they grow back.
	sentAt [64]atomic.Int64 // when picture number n was written, at index n%64 (unix nanoseconds)
	level  atomic.Uint64    // 0.12 (smallest pictures) to 1 (as asked for), as float64 bits
	slow   atomic.Int64     // how many times the pictures were shrunk, for the log
	fixed  bool             // adapt=0: never adapt (for tests and diagnosis)

	// A phone whose acknowledgements never arrive (blocked, failing, an app bug) must not stall the stream waiting for them:
	// if none has come within the first few seconds, flow control is dropped for this stream and TCP's own back-pressure is all
	// that holds pictures back.
	// How much is on its way: a big picture is the only one in flight (it would otherwise make the next one wait behind it, so the
	// phone would show a screen that is already old), while small partial updates may go out in quick succession.
	pending      atomic.Int64 // pictures made but not yet written (they will be in flight next)
	pendingBytes atomic.Int64
	totalBytes   atomic.Int64
	cumBytes     [64]atomic.Int64 // bytes written up to and including picture n, at index n%64

	// What the agent has been spending its time on, as a running average per picture (microseconds): the phone shows it, so
	// a slow stream can be told apart as capture, encoding, sending, or waiting for acknowledgements.
	avg [4]atomic.Int64

	began     time.Time
	everAcked atomic.Bool
	gaveUp    atomic.Bool
}

const (
	statCapture, statEncode, statWrite, statWait = 0, 1, 2, 3
	ackGracePeriod                               = 3 * time.Second
	// About what a 6 Mbit/s link carries in one round trip: more than this unacknowledged means pictures queue up.
	maxUnackedBytes = 48 << 10
)

// unackedBytes is how many bytes are on their way or about to be: written but not confirmed, or made and waiting to be written.
func (f *streamFlow) unackedBytes() int64 {
	acked := f.acked.Load()
	written := f.totalBytes.Load()
	if acked > 0 {
		written -= f.cumBytes[acked%int64(len(f.cumBytes))].Load()
	}
	return written + f.pendingBytes.Load()
}

func (f *streamFlow) note(which int, d time.Duration) {
	old := f.avg[which].Load()
	f.avg[which].Store((old*3 + d.Microseconds()) / 4)
}

// statsHeader is the averages as "capture=5;encode=20;write=300;wait=1800" (milliseconds).
func (f *streamFlow) statsHeader() string {
	ms := func(i int) int64 { return f.avg[i].Load() / 1000 }
	return fmt.Sprintf("capture=%d;encode=%d;write=%d;wait=%d", ms(statCapture), ms(statEncode), ms(statWrite), ms(statWait))
}

func (f *streamFlow) enqueued(n int) { f.pending.Add(1); f.pendingBytes.Add(int64(n)) }
func (f *streamFlow) unqueued(n int) { f.pending.Add(-1); f.pendingBytes.Add(-int64(n)) } // written, or dropped as stale

const (
	minLevel       = 0.12
	tooSlow        = 300 * time.Millisecond // a picture took longer than this to be acknowledged: shrink
	fastEnough     = 120 * time.Millisecond // shorter than this: grow back
	minAdaptedQual = 22
)

func (f *streamFlow) currentLevel() float64 { return math.Float64frombits(f.level.Load()) }

// observe is told how long the newest acknowledged picture took, and adjusts the level (multiplicative decrease, slow
// increase, so it settles just under what the link can carry).
func (f *streamFlow) observe(took time.Duration) {
	if f.fixed {
		return
	}
	level := f.currentLevel()
	switch {
	case took > tooSlow:
		level = math.Max(minLevel, level*math.Min(0.7, float64(tooSlow)/float64(took))) // the later it was, the harder to shrink
		f.slow.Add(1)
	case took < fastEnough:
		level = math.Min(1, level+0.04)
	}
	f.level.Store(math.Float64bits(level))
}

// shaped turns what the phone asked for into what to make now: smaller and rougher as the level drops.
func (f *streamFlow) shaped(width, quality int) (int, int) {
	level := f.currentLevel()
	w := max(int(float64(width)*(0.45+0.55*level)), 160)
	q := quality
	if quality > minAdaptedQual {
		q = minAdaptedQual + int(float64(quality-minAdaptedQual)*level)
	}
	return min(w, width), q
}

var activeStreams sync.Map // stream id -> *streamFlow

func newStreamFlow(window int64) *streamFlow {
	var raw [8]byte
	rand.Read(raw[:])
	f := &streamFlow{id: hex.EncodeToString(raw[:]), window: window}
	f.level.Store(math.Float64bits(1))
	f.began = time.Now()
	f.progress.Store(time.Now().UnixNano())
	activeStreams.Store(f.id, f)
	return f
}

func (f *streamFlow) close() { activeStreams.Delete(f.id) }

// waitForRoom blocks while `window` pictures are already out and unacknowledged. It returns false if the stream ended.
// If no acknowledgement arrives for 2 seconds it stops waiting for them (they may have been lost) rather than freeze.
func (f *streamFlow) waitForRoom(ctx context.Context) bool {
	for ctx.Err() == nil {
		if f.gaveUp.Load() {
			return true
		}
		if !f.everAcked.Load() && time.Since(f.began) > ackGracePeriod && f.sent.Load() >= f.window {
			f.gaveUp.Store(true)
			log.Printf("screen stream: the phone has not acknowledged any picture in %v, so pictures are sent without waiting for it", ackGracePeriod)
			return true
		}
		if inFlight := f.sent.Load() - f.acked.Load() + f.pending.Load(); inFlight == 0 || (inFlight < f.window && f.unackedBytes() < maxUnackedBytes) {
			f.progress.Store(time.Now().UnixNano())
			return true
		}
		if time.Since(time.Unix(0, f.progress.Load())) > 2*time.Second {
			f.acked.Store(f.sent.Load())
			return true
		}
		sleepCtx(ctx, 2*time.Millisecond)
	}
	return false
}

// ackHandler serves POST /screen/ack?id=<stream id>&n=<pictures received so far>.
func ackHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		v, ok := activeStreams.Load(r.URL.Query().Get("id"))
		if !ok {
			http.Error(w, "no such stream", http.StatusNotFound)
			return
		}
		f := v.(*streamFlow)
		n, err := strconv.ParseInt(r.URL.Query().Get("n"), 10, 64)
		if err != nil || n < 0 {
			http.Error(w, "n must be a number", http.StatusBadRequest)
			return
		}
		if n > f.sent.Load() { // can't have received more than was sent
			n = f.sent.Load()
		}
		f.everAcked.Store(true)
		advanced := false
		for {
			old := f.acked.Load()
			if n <= old {
				break
			}
			if f.acked.CompareAndSwap(old, n) {
				advanced = true
				break
			}
		}
		now := time.Now()
		f.progress.Store(now.UnixNano())
		if advanced && f.sent.Load()-n < int64(len(f.sentAt)) {
			if at := f.sentAt[n%int64(len(f.sentAt))].Load(); at != 0 {
				f.observe(now.Sub(time.Unix(0, at)))
			}
		}
		w.Header().Set("X-FC-Stats", f.statsHeader())
		w.WriteHeader(http.StatusNoContent)
	})
}

// speedTestHandler serves GET /speedtest?kb=256: that many kilobytes of data that does not compress, so the phone can time
// a plain download over the very same path the picture stream uses (the phone's "Speed" readout does). If this is fast and
// the stream is slow the stream is at fault; if this is slow too, the network between the phone and the PC is.
func speedTestHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kb := intParam(r, "kb", 256, 1, 4096)
		block := make([]byte, 1024)
		seed := uint32(time.Now().UnixNano())
		for i := range block {
			seed = seed*1664525 + 1013904223
			block[i] = byte(seed >> 24)
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(kb*1024))
		w.Header().Set("Cache-Control", "no-store")
		for i := 0; i < kb; i++ {
			if _, err := w.Write(block); err != nil {
				return
			}
		}
	})
}

func wholeJPEG(buf *bytes.Buffer, img *image.RGBA, quality int) ([]byte, error) {
	buf.Reset()
	if err := jpeg.Encode(buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return append([]byte(nil), buf.Bytes()...), nil
}

// withStamp puts the capture time in front of a message (see streamStats.stamp).
func withStamp(message []byte, sinceStart time.Duration) []byte {
	out := make([]byte, 8, 8+len(message))
	copy(out, "FCT2")
	binary.BigEndian.PutUint32(out[4:], uint32(max(sinceStart.Milliseconds(), 0)))
	return append(out, message...)
}
