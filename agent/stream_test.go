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
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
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
			if len(data) >= 4 && string(data[:4]) == tileMagic { // a partial picture: counted, not decoded here
				got <- frame{w: -1}
				continue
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
// corner as 12 black or white squares, so a test can tell how old a picture is when it arrives. It makes pictures of
// whatever width it is asked for, so shrinking them really makes them smaller.
type seqScreen struct {
	made  atomic.Int64
	times sync.Map // picture number -> when it was made
}

func (*seqScreen) Supported() bool { return true }
func (s *seqScreen) Capture(width int) (*image.RGBA, error) {
	n := s.made.Add(1)
	s.times.Store(n, time.Now())
	w, h := width, width*9/16
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := uint32(n)*2654435761 + 1
	for i := 0; i < len(img.Pix); i += 4 {
		r = r*1664525 + 1013904223
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = uint8(r>>8), uint8(r>>16), uint8(r>>24), 255
	}
	cell := w / 16
	for bit := 0; bit < 12; bit++ {
		c := color.RGBA{0, 0, 0, 255}
		if n>>bit&1 == 1 {
			c = color.RGBA{255, 255, 255, 255}
		}
		for y := 0; y < cell; y++ {
			for x := 0; x < cell; x++ {
				img.SetRGBA(bit*cell+x, y, c)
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
	cell := img.Bounds().Dx() / 16
	var n int64
	for bit := 0; bit < 12; bit++ {
		y, _, _, _ := img.At(bit*cell+cell/2, cell/2).RGBA()
		if y>>8 > 128 {
			n |= 1 << bit
		}
	}
	return n
}

// slowListener limits how fast the server can write to each connection, like a slow link (a Tailscale relay, weak Wi-Fi).
type slowListener struct {
	net.Listener
	bytesPerSecond int
}

func (l slowListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	return &slowConn{Conn: c, bps: l.bytesPerSecond}, err
}

type slowConn struct {
	net.Conn
	bps int
}

func (c *slowConn) Write(p []byte) (int, error) {
	written := 0
	for written < len(p) {
		n, err := c.Conn.Write(p[written:min(written+4096, len(p))])
		written += n
		if err != nil {
			return written, err
		}
		time.Sleep(time.Duration(n) * time.Second / time.Duration(c.bps))
	}
	return written, nil
}

func newStreamServer(src screenSource, bytesPerSecond int) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("/screen/stream", streamHandler(src))
	mux.Handle("/screen/ack", ackHandler())
	srv := httptest.NewUnstartedServer(mux)
	if bytesPerSecond > 0 {
		srv.Listener = slowListener{srv.Listener, bytesPerSecond}
	}
	srv.Start()
	return srv
}

// readerStats is what a client saw over a while: how old pictures were when they arrived, and how many arrived.
type readerStats struct {
	received          int
	meanAge, worstAge time.Duration
	kilobytes         int
}

// readFor reads the stream for d with a client that acknowledges every picture straight away (as the app does) and
// returns the ages of pictures after the first `warmup`.
func readFor(t *testing.T, base string, src *seqScreen, query string, warmup, d time.Duration, pause time.Duration) readerStats {
	t.Helper()
	resp, err := http.Get(base + "/screen/stream?width=1280&quality=60&fps=30&" + query)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", err, resp)
	}
	defer resp.Body.Close()
	id := resp.Header.Get("X-Stream-Id")
	started := time.Now()
	var st readerStats
	var total time.Duration
	var counted, got int
	for time.Since(started) < d {
		var head [4]byte
		if _, err := io.ReadFull(resp.Body, head[:]); err != nil {
			break
		}
		data := make([]byte, binary.BigEndian.Uint32(head[:]))
		if _, err := io.ReadFull(resp.Body, data); err != nil {
			break
		}
		got++
		if id != "" {
			r, err := http.Post(fmt.Sprintf("%s/screen/ack?id=%s&n=%d", base, id, got), "", nil)
			if err != nil || r.StatusCode != http.StatusNoContent {
				t.Fatalf("ack failed: %v %v", err, r)
			}
			r.Body.Close()
		}
		if time.Since(started) > warmup {
			made, _ := src.times.Load(pictureNumber(t, data))
			age := time.Since(made.(time.Time))
			total += age
			counted++
			st.worstAge = max(st.worstAge, age)
			st.kilobytes += len(data) / 1024
		}
		time.Sleep(pause)
	}
	st.received = counted
	if counted > 0 {
		st.meanAge = total / time.Duration(counted)
		st.kilobytes /= counted
	}
	return st
}

func TestWithAcknowledgementsAPictureIsNeverFarBehind(t *testing.T) {
	// A client that handles only 8 pictures a second, on a fast link: pictures must not queue up in buffers.
	src := &seqScreen{}
	srv := newStreamServer(src, 0)
	defer srv.Close()
	st := readFor(t, srv.URL, src, "ack=1", time.Second, 4*time.Second, 120*time.Millisecond)
	t.Logf("slow reader, with acknowledgements: %d pictures, average age %v, oldest %v", st.received, st.meanAge, st.worstAge)
	if st.received < 10 {
		t.Fatalf("only %d pictures arrived", st.received)
	}
	if st.meanAge > 700*time.Millisecond {
		t.Fatalf("pictures were %v old on average: the stream queued up", st.meanAge)
	}
}

func TestAdaptModeShrinksPicturesOnASlowLink(t *testing.T) {
	// 300 KB/s is about 2.4 Mbit/s: far too little for full-size busy pictures (several hundred KB each).
	const link = 300 * 1024
	fixed := &seqScreen{}
	srvFixed := newStreamServer(fixed, link)
	defer srvFixed.Close()
	before := readFor(t, srvFixed.URL, fixed, "ack=1&adapt=0", 4*time.Second, 11*time.Second, 0)

	adaptive := &seqScreen{}
	srvAdaptive := newStreamServer(adaptive, link)
	defer srvAdaptive.Close()
	after := readFor(t, srvAdaptive.URL, adaptive, "ack=1&adapt=1", 4*time.Second, 11*time.Second, 0)

	t.Logf("slow link, full-size pictures: %d pictures, %d KB each, average age %v, oldest %v", before.received, before.kilobytes, before.meanAge, before.worstAge)
	t.Logf("slow link, adapting:           %d pictures, %d KB each, average age %v, oldest %v", after.received, after.kilobytes, after.meanAge, after.worstAge)
	if after.received < 4 {
		t.Fatalf("only %d pictures arrived once adapted", after.received)
	}
	if after.kilobytes*10 > before.kilobytes*8 {
		t.Fatalf("adapting did not make pictures smaller: %d KB against %d KB", after.kilobytes, before.kilobytes)
	}
	if after.meanAge > before.meanAge {
		t.Fatalf("adapting made pictures older: %v against %v", after.meanAge, before.meanAge)
	}
}

func TestAPhoneThatNeverAcknowledgesDoesNotStallTheStream(t *testing.T) {
	src := &seqScreen{}
	srv := newStreamServer(src, 0)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/screen/stream?width=640&quality=50&fps=30&ack=1")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", err, resp)
	}
	defer resp.Body.Close()
	started := time.Now()
	late := 0
	for time.Since(started) < 7*time.Second {
		var head [4]byte
		if _, err := io.ReadFull(resp.Body, head[:]); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(resp.Body, make([]byte, binary.BigEndian.Uint32(head[:]))); err != nil {
			t.Fatal(err)
		}
		if time.Since(started) > 4*time.Second { // after the grace period, with no acknowledgement ever sent
			late++
		}
	}
	t.Logf("pictures between 4 and 7 s without any acknowledgement: %d", late)
	if late < 15 {
		t.Fatalf("only %d pictures in 3 seconds: the stream kept waiting for acknowledgements that never came", late)
	}
}

func TestABigPictureIsTheOnlyOneInFlight(t *testing.T) {
	// Whole noisy pictures are hundreds of KB each; with acknowledgements arriving 100 ms late, a second picture must not
	// be sent while the first is unconfirmed (it would only queue behind it and be old on arrival).
	src := &seqScreen{}
	srv := newStreamServer(src, 0)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/screen/stream?width=1280&quality=60&fps=30&ack=1")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", err, resp)
	}
	defer resp.Body.Close()
	id := resp.Header.Get("X-Stream-Id")
	v, _ := activeStreams.Load(id)
	flow := v.(*streamFlow)
	var worst atomic.Int64
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
				worst.Store(max(worst.Load(), flow.sent.Load()-flow.acked.Load()))
			}
		}
	}()
	for i := 1; i <= 12; i++ {
		var head [4]byte
		if _, err := io.ReadFull(resp.Body, head[:]); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(resp.Body, make([]byte, binary.BigEndian.Uint32(head[:]))); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		r, _ := http.Post(fmt.Sprintf("%s/screen/ack?id=%s&n=%d", srv.URL, id, i), "", nil)
		r.Body.Close()
	}
	t.Logf("most pictures in flight at once: %d", worst.Load())
	if worst.Load() > 1 {
		t.Fatalf("%d big pictures were in flight at once", worst.Load())
	}
}
