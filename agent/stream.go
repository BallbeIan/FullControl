package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"image"
	"image/jpeg"
	"log"
	"net/http"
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
// the id comes from the X-Stream-Id header), and the PC never has more than `window` (default 3) pictures sent but not yet
// acknowledged. Without this, pictures a slow link can't carry pile up in buffers on the way (the socket, the link between
// the service and its helper, the network) and the phone shows what the screen looked like many seconds ago. With it the
// delay is bounded by a few pictures however slow the link is. Without `ack=1` (app 1.1) there is no such limit.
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
			flow = newStreamFlow(int64(intParam(r, "window", 3, 1, 30)))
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
		stats := &streamStats{}
		go produceFrames(ctx, src, first, width, quality, time.Second/time.Duration(fps), frames, stats, flow)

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
				stats.log(sent, time.Since(started))
				return
			case jpegBytes := <-frames:
				control.SetWriteDeadline(time.Now().Add(10 * time.Second)) // a stuck phone must not hold the stream for ever
				var head [4]byte
				binary.BigEndian.PutUint32(head[:], uint32(len(jpegBytes)))
				if _, err := w.Write(head[:]); err != nil {
					stats.log(sent, time.Since(started))
					return
				}
				if _, err := w.Write(jpegBytes); err != nil {
					stats.log(sent, time.Since(started))
					return
				}
				flusher.Flush()
				sent++
				if flow != nil {
					flow.sent.Add(1)
				}
			}
		}
	})
}

// streamStats remembers how long capturing and encoding take, for the log: that is what decides how smooth the view is.
type streamStats struct {
	frames          int
	capture, encode time.Duration
}

func (s *streamStats) log(sent int, took time.Duration) {
	if s.frames == 0 || took < time.Second {
		return
	}
	log.Printf("screen stream ended: %d pictures sent in %.1fs (%.1f a second); per picture: capture %d ms, encode %d ms",
		sent, took.Seconds(), float64(sent)/took.Seconds(), (s.capture / time.Duration(s.frames)).Milliseconds(), (s.encode / time.Duration(s.frames)).Milliseconds())
}

var crcTable = crc32.MakeTable(crc32.Castagnoli) // uses the CPU's own checksum instruction

func produceFrames(ctx context.Context, src screenSource, first *image.RGBA, width, quality int, interval time.Duration, out chan []byte, stats *streamStats, flow *streamFlow) {
	var buf bytes.Buffer
	var lastSum uint32
	var lastSent time.Time
	haveLast := false
	img := first
	failures := 0
	for ctx.Err() == nil {
		if flow != nil && !flow.waitForRoom(ctx) {
			return
		}
		began := time.Now()
		if img == nil {
			captured, err := src.Capture(width)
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
		if img.Bounds().Dx() > width {
			img = scaleTo(img, width)
		}
		sum := crc32.Checksum(img.Pix, crcTable)
		if haveLast && sum == lastSum && time.Since(lastSent) < 2*time.Second {
			img = nil
			sleepCtx(ctx, max(interval-time.Since(began), 15*time.Millisecond))
			continue
		}
		encodeStart := time.Now()
		buf.Reset()
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			return
		}
		stats.encode += time.Since(encodeStart)
		stats.frames++
		data := append([]byte(nil), buf.Bytes()...)
		// Keep only the newest picture waiting: if the previous one has not gone out yet, it is stale, so drop it.
		select {
		case out <- data:
		default:
			select {
			case <-out:
			default:
			}
			out <- data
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
}

var activeStreams sync.Map // stream id -> *streamFlow

func newStreamFlow(window int64) *streamFlow {
	var raw [8]byte
	rand.Read(raw[:])
	f := &streamFlow{id: hex.EncodeToString(raw[:]), window: window}
	f.progress.Store(time.Now().UnixNano())
	activeStreams.Store(f.id, f)
	return f
}

func (f *streamFlow) close() { activeStreams.Delete(f.id) }

// waitForRoom blocks while `window` pictures are already out and unacknowledged. It returns false if the stream ended.
// If no acknowledgement arrives for 2 seconds it stops waiting for them (they may have been lost) rather than freeze.
func (f *streamFlow) waitForRoom(ctx context.Context) bool {
	for ctx.Err() == nil {
		if f.sent.Load()-f.acked.Load() < f.window {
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
		for {
			old := f.acked.Load()
			if n <= old || f.acked.CompareAndSwap(old, n) {
				break
			}
		}
		f.progress.Store(time.Now().UnixNano())
		w.WriteHeader(http.StatusNoContent)
	})
}
