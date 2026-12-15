package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/jpeg"
	"log"
	"net/http"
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
		go produceFrames(ctx, src, first, width, quality, time.Second/time.Duration(fps), frames, stats)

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

func produceFrames(ctx context.Context, src screenSource, first *image.RGBA, width, quality int, interval time.Duration, out chan []byte, stats *streamStats) {
	var buf bytes.Buffer
	var lastSum uint32
	var lastSent time.Time
	haveLast := false
	img := first
	failures := 0
	for ctx.Err() == nil {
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
