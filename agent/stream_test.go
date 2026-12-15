package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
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
