package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// ---- boxScaleBGRA ----

func bgra(w, h int, f func(x, y int) (r, g, b byte)) []byte {
	p := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b := f(x, y)
			i := (y*w + x) * 4
			p[i], p[i+1], p[i+2], p[i+3] = b, g, r, 0 // Windows order: blue, green, red, unused
		}
	}
	return p
}

func TestBoxScaleKeepsColoursTheRightWayRound(t *testing.T) {
	img := boxScaleBGRA(bgra(8, 8, func(x, y int) (byte, byte, byte) { return 200, 100, 50 }), 8, 8, 8, 8)
	if got := img.RGBAAt(3, 3); got != (color.RGBA{200, 100, 50, 255}) {
		t.Fatalf("red, green, blue came out as %v", got)
	}
}

func TestBoxScaleAveragesBlocks(t *testing.T) {
	// left half white, right half black: a 2:1 shrink gives the same halves; a 4:1 shrink to 1 pixel is mid grey
	src := bgra(8, 8, func(x, y int) (byte, byte, byte) {
		if x < 4 {
			return 255, 255, 255
		}
		return 0, 0, 0
	})
	two := boxScaleBGRA(src, 8, 8, 4, 4)
	if two.RGBAAt(0, 0).R != 255 || two.RGBAAt(3, 3).R != 0 || two.Bounds().Dx() != 4 || two.Bounds().Dy() != 4 {
		t.Fatalf("2:1 gave %v %v", two.RGBAAt(0, 0), two.RGBAAt(3, 3))
	}
	one := boxScaleBGRA(src, 8, 8, 1, 1)
	if r := one.RGBAAt(0, 0).R; r < 126 || r > 129 {
		t.Fatalf("average of half white, half black was %d", r)
	}
}

func TestBoxScaleHandlesAwkwardSizes(t *testing.T) {
	// not a whole-number ratio, odd sizes, more rows than workers: must not panic or leave rows empty
	src := bgra(1366, 768, func(x, y int) (byte, byte, byte) { return 90, 90, 90 })
	img := boxScaleBGRA(src, 1366, 768, 1000, 562)
	for _, y := range []int{0, 1, 280, 561} {
		if img.RGBAAt(999, y) != (color.RGBA{90, 90, 90, 255}) || img.RGBAAt(0, y) != (color.RGBA{90, 90, 90, 255}) {
			t.Fatalf("row %d was not filled: %v", y, img.RGBAAt(999, y))
		}
	}
}

// ---- /screen/stream ----

// readFrames reads length-prefixed JPEGs from the stream until the deadline, returning their sizes (width of each).
func readFrames(t *testing.T, body io.Reader, d time.Duration) []int {
	t.Helper()
	var widths []int
	done := time.After(d)
	type frame struct {
		w   int
		err error
	}
	got := make(chan frame)
	go func() {
		for {
			var head [4]byte
			if _, err := io.ReadFull(body, head[:]); err != nil {
				got <- frame{err: err}
				return
			}
			data := make([]byte, binary.BigEndian.Uint32(head[:]))
			if _, err := io.ReadFull(body, data); err != nil {
				got <- frame{err: err}
				return
			}
			img, err := jpeg.Decode(bytes.NewReader(data))
			if err != nil {
				got <- frame{err: err}
				return
			}
			got <- frame{w: img.Bounds().Dx()}
		}
	}()
	for {
		select {
		case f := <-got:
			if f.err != nil {
				return widths
			}
			widths = append(widths, f.w)
		case <-done:
			return widths
		}
	}
}

func TestStreamDeliversManyDecodablePictures(t *testing.T) {
	srv := httptest.NewServer(streamHandler(dryRunScreen{}))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "?width=640&fps=30")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", err, resp)
	}
	defer resp.Body.Close()
	widths := readFrames(t, resp.Body, 1500*time.Millisecond)
	if len(widths) < 8 { // one picture per request would manage a handful; a stream should do far better
		t.Fatalf("only %d pictures in 1.5 seconds", len(widths))
	}
	for _, w := range widths {
		if w != 640 {
			t.Fatalf("asked for width 640, got %d", w)
		}
	}
}

type stillScreen struct{ captures atomic.Int32 }

func (*stillScreen) Supported() bool { return true }
func (s *stillScreen) Capture(int) (*image.RGBA, error) {
	s.captures.Add(1)
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for i := range img.Pix {
		img.Pix[i] = 120
	}
	return img, nil
}

func TestStreamDoesNotResendAStillScreen(t *testing.T) {
	still := &stillScreen{}
	srv := httptest.NewServer(streamHandler(still))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	widths := readFrames(t, resp.Body, 1200*time.Millisecond)
	if len(widths) != 1 {
		t.Fatalf("a screen that never changes should be sent once in 1.2 seconds, got %d", len(widths))
	}
	if still.captures.Load() < 5 {
		t.Fatalf("it must keep checking for changes, but captured only %d times", still.captures.Load())
	}
}

type brokenScreen struct{}

func (brokenScreen) Supported() bool                  { return true }
func (brokenScreen) Capture(int) (*image.RGBA, error) { return nil, errors.New("no desktop") }

func TestStreamWithNothingToShowIsAnError(t *testing.T) {
	srv := httptest.NewServer(streamHandler(brokenScreen{}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestStreamStopsWhenThePhoneLeaves(t *testing.T) {
	srv := httptest.NewServer(streamHandler(dryRunScreen{}))
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var head [4]byte
	io.ReadFull(resp.Body, head[:])
	resp.Body.Close()
	closed := make(chan struct{})
	go func() { srv.Close(); close(closed) }() // blocks until the handler has returned
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream kept running after the client disconnected")
	}
}

// ---- latency when the client is slower than the PC ----

// seqScreen makes big, noisy pictures (like a busy screen: large JPEGs) that carry their own number in the top-left
// corner as 12 black or white squares, so a test can tell how old a picture is when it arrives.
type seqScreen struct{ made atomic.Int64 }

func (*seqScreen) Supported() bool { return true }
func (s *seqScreen) Capture(int) (*image.RGBA, error) {
	n := s.made.Add(1)
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	r := uint32(n)*2654435761 + 1
	for i := 0; i < len(img.Pix); i += 4 {
		r = r*1664525 + 1013904223
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = uint8(r>>8), uint8(r>>16), uint8(r>>24), 255
	}
	for bit := 0; bit < 12; bit++ {
		c := color.RGBA{0, 0, 0, 255}
		if n>>bit&1 == 1 {
			c = color.RGBA{255, 255, 255, 255}
		}
		for y := 0; y < 40; y++ {
			for x := 0; x < 40; x++ {
				img.SetRGBA(bit*40+x, y, c)
			}
		}
	}
	return img, nil
}

func pictureNumber(t *testing.T, data []byte) int64 {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var n int64
	for bit := 0; bit < 12; bit++ {
		y, _, _, _ := img.At(bit*40+20, 20).RGBA()
		if y>>8 > 128 {
			n |= 1 << bit
		}
	}
	return n
}

// slowClient reads pictures at about 8 a second (much slower than the PC can make them) for a while and reports how many
// pictures behind the newest one each arriving picture was. If ack is true it acknowledges every picture like the app does.
func slowClient(t *testing.T, base string, src *seqScreen, ack bool, d time.Duration) (worstLag int64, received int) {
	t.Helper()
	url := base + "?width=1280&quality=60&fps=30"
	if ack {
		url += "&ack=1"
	}
	resp, err := http.Get(url)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", err, resp)
	}
	defer resp.Body.Close()
	id := resp.Header.Get("X-Stream-Id")
	if ack && id == "" {
		t.Fatal("no stream id for acknowledgements")
	}
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		var head [4]byte
		if _, err := io.ReadFull(resp.Body, head[:]); err != nil {
			break
		}
		data := make([]byte, binary.BigEndian.Uint32(head[:]))
		if _, err := io.ReadFull(resp.Body, data); err != nil {
			break
		}
		received++
		if ack {
			r, err := http.Post(fmt.Sprintf("%s/ack?id=%s&n=%d", strings.TrimSuffix(base, "/stream"), id, received), "", nil)
			if err != nil || r.StatusCode != http.StatusNoContent {
				t.Fatalf("ack failed: %v %v", err, r)
			}
			r.Body.Close()
		}
		// ignore the first second, while things warm up
		if received > 8 {
			if lag := src.made.Load() - pictureNumber(t, data); lag > worstLag {
				worstLag = lag
			}
		}
		time.Sleep(120 * time.Millisecond)
	}
	return worstLag, received
}

func newStreamServer(src screenSource) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("/screen/stream", streamHandler(src))
	mux.Handle("/screen/ack", ackHandler())
	return httptest.NewServer(mux)
}

func TestWithAcknowledgementsAPictureIsNeverFarBehind(t *testing.T) {
	src := &seqScreen{}
	srv := newStreamServer(src)
	defer srv.Close()
	worst, received := slowClient(t, srv.URL+"/screen/stream", src, true, 4*time.Second)
	t.Logf("with acknowledgements: %d pictures received, the oldest was %d pictures behind", received, worst)
	if received < 15 {
		t.Fatalf("only %d pictures arrived", received)
	}
	// The bound is the window (3) plus what is being made and sent, and jitter on a slow machine: a few pictures. Without
	// flow control the delay keeps growing (80+ pictures behind on a fast machine), so 20 cleanly tells them apart.
	if worst > 20 {
		t.Fatalf("a picture arrived %d pictures late: the stream queued up", worst)
	}
}

func TestWithoutAcknowledgementsASlowClientFallsFarBehind(t *testing.T) {
	// This documents the problem the acknowledgements solve (the 1.1 app does not send them): the pictures pile up in
	// buffers between the PC and the phone, so what the phone shows is old. Only logged, not asserted: how much piles up
	// depends on the machine's buffers and speed (80+ pictures behind locally, less on a slow CI machine).
	src := &seqScreen{}
	srv := newStreamServer(src)
	defer srv.Close()
	worst, _ := slowClient(t, srv.URL+"/screen/stream", src, false, 4*time.Second)
	t.Logf("without acknowledgements: the oldest picture was %d pictures behind", worst)
}
