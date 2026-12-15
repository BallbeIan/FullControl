package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// movingSquare is a desktop-like picture: a detailed fixed background with a small square that moves a step each time.
type movingSquare struct {
	background *image.RGBA
	n          atomic.Int64
}

func newMovingSquare(width int) *movingSquare {
	h := width * 9 / 16
	bg := image.NewRGBA(image.Rect(0, 0, width, h))
	r := uint32(7)
	for y := 0; y < h; y++ {
		for x := 0; x < width; x++ {
			r = r*1664525 + 1013904223
			v := uint8(r >> 28) // faint noise on a gradient: like text and icons, costs real bytes
			bg.SetRGBA(x, y, color.RGBA{uint8(x*255/width) + v, uint8(y*255/h) + v, 90 + v, 255})
		}
	}
	return &movingSquare{background: bg}
}

func (*movingSquare) Supported() bool { return true }
func (m *movingSquare) Capture(width int) (*image.RGBA, error) {
	n := int(m.n.Add(1))
	img := image.NewRGBA(m.background.Bounds())
	copy(img.Pix, m.background.Pix)
	x := (n * 23) % (img.Bounds().Dx() - 80)
	y := (n * 11) % (img.Bounds().Dy() - 80)
	draw.Draw(img, image.Rect(x, y, x+64, y+64), image.NewUniform(color.RGBA{255, 40, 40, 255}), image.Point{}, draw.Src)
	return img, nil
}

// applyMessage is what a client does with one message: a whole JPEG replaces the canvas, a tile packet draws rectangles on it.
func applyMessage(t *testing.T, canvas *image.RGBA, msg []byte) *image.RGBA {
	t.Helper()
	if len(msg) >= 2 && msg[0] == 0xFF && msg[1] == 0xD8 {
		img, err := jpeg.Decode(bytes.NewReader(msg))
		if err != nil {
			t.Fatal(err)
		}
		canvas = image.NewRGBA(img.Bounds())
		draw.Draw(canvas, canvas.Bounds(), img, image.Point{}, draw.Src)
		return canvas
	}
	if string(msg[:4]) != tileMagic {
		t.Fatalf("unknown message start %q", msg[:4])
	}
	w, h, n := int(binary.BigEndian.Uint16(msg[4:])), int(binary.BigEndian.Uint16(msg[6:])), int(binary.BigEndian.Uint16(msg[8:]))
	if canvas == nil || canvas.Bounds().Dx() != w || canvas.Bounds().Dy() != h {
		t.Fatalf("tile packet for a %dx%d picture but the canvas is %v", w, h, canvas)
	}
	pos := 10
	for i := 0; i < n; i++ {
		x, y := int(binary.BigEndian.Uint16(msg[pos:])), int(binary.BigEndian.Uint16(msg[pos+2:]))
		length := int(binary.BigEndian.Uint32(msg[pos+8:]))
		img, err := jpeg.Decode(bytes.NewReader(msg[pos+12 : pos+12+length]))
		if err != nil {
			t.Fatal(err)
		}
		draw.Draw(canvas, image.Rect(x, y, x+img.Bounds().Dx(), y+img.Bounds().Dy()), img, image.Point{}, draw.Src)
		pos += 12 + length
	}
	return canvas
}

func meanDifference(a, b *image.RGBA) float64 {
	var total int
	for i := 0; i < len(a.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			d := int(a.Pix[i+c]) - int(b.Pix[i+c])
			total += max(d, -d)
		}
	}
	return float64(total) / float64(len(a.Pix)/4*3)
}

func TestChangedRectIsBlockAlignedAndCoversTheChange(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 200, 100))
	b := image.NewRGBA(a.Bounds())
	if _, changed := changedRect(a, b); changed {
		t.Fatal("identical pictures reported as changed")
	}
	b.SetRGBA(37, 41, color.RGBA{1, 2, 3, 255})
	b.SetRGBA(90, 60, color.RGBA{1, 2, 3, 255})
	r, changed := changedRect(a, b)
	if !changed || r != image.Rect(32, 32, 96, 64) {
		t.Fatalf("got %v %v", r, changed)
	}
	b.SetRGBA(199, 99, color.RGBA{1, 2, 3, 255}) // the corner: the rectangle must stay inside the picture
	if r, _ := changedRect(a, b); r.Max != image.Pt(200, 100) {
		t.Fatalf("rectangle leaves the picture: %v", r)
	}
}

func TestTilesStreamRebuildsThePictureAndSendsFarLessThanWholePictures(t *testing.T) {
	read := func(query string, messages int) (sizes []int, final *image.RGBA, expected *movingSquare) {
		src := newMovingSquare(1280)
		srv := newStreamServer(src, 0)
		defer srv.Close()
		resp, err := http.Get(srv.URL + "/screen/stream?width=1280&quality=60&fps=60&ack=1&" + query)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%v %v", err, resp)
		}
		defer resp.Body.Close()
		id := resp.Header.Get("X-Stream-Id")
		var canvas *image.RGBA
		for i := 1; i <= messages; i++ {
			var head [4]byte
			if _, err := io.ReadFull(resp.Body, head[:]); err != nil {
				t.Fatal(err)
			}
			msg := make([]byte, binary.BigEndian.Uint32(head[:]))
			if _, err := io.ReadFull(resp.Body, msg); err != nil {
				t.Fatal(err)
			}
			canvas = applyMessage(t, canvas, msg)
			sizes = append(sizes, len(msg))
			r, _ := http.Post(fmt.Sprintf("%s/screen/ack?id=%s&n=%d", srv.URL, id, i), "", nil)
			r.Body.Close()
			final = canvas
		}
		time.Sleep(50 * time.Millisecond)
		return sizes, final, src
	}
	whole, wholeCanvas, _ := read("", 20)
	tiles, canvas, _ := read("tiles=1", 20)
	sum := func(v []int) (n int) {
		for _, x := range v[1:] { // the first picture is whole in both
			n += x
		}
		return
	}
	t.Logf("20 pictures, bytes after the first: whole %d, tiles %d (first picture %d)", sum(whole), sum(tiles), tiles[0])
	if sum(tiles)*5 > sum(whole) {
		t.Fatalf("tiles sent %d bytes against %d for whole pictures: not much saved", sum(tiles), sum(whole))
	}
	// What the client rebuilt must look as good as whole pictures do against the real screen (both lose some detail to JPEG).
	bg := newMovingSquare(1280).background
	dTiles, dWhole := meanDifference(canvas, bg), meanDifference(wholeCanvas, bg)
	t.Logf("difference from the screen: tiles %.2f, whole pictures %.2f", dTiles, dWhole)
	if dTiles > dWhole+1.5 {
		t.Fatalf("the rebuilt picture is worse than whole pictures: %.2f against %.2f", dTiles, dWhole)
	}
}

func TestAnUnchangedScreenSendsOnlyHeartbeats(t *testing.T) {
	src := &fixedScreen{img: newMovingSquare(640).background}
	srv := newStreamServer(src, 0)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/screen/stream?width=640&fps=30&tiles=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	read := func() []byte {
		var head [4]byte
		io.ReadFull(resp.Body, head[:])
		msg := make([]byte, binary.BigEndian.Uint32(head[:]))
		io.ReadFull(resp.Body, msg)
		return msg
	}
	if first := read(); first[0] != 0xFF {
		t.Fatal("the first message must be a whole picture")
	}
	if beat := read(); string(beat[:4]) != tileMagic || binary.BigEndian.Uint16(beat[8:]) != 0 || len(beat) != 10 {
		t.Fatalf("expected a heartbeat, got %d bytes %q", len(beat), beat[:min(len(beat), 4)])
	}
}

type fixedScreen struct{ img *image.RGBA }

func (*fixedScreen) Supported() bool { return true }
func (f *fixedScreen) Capture(int) (*image.RGBA, error) {
	c := image.NewRGBA(f.img.Bounds())
	copy(c.Pix, f.img.Pix)
	return c, nil
}

func TestStampedMessagesCarryTheCaptureTime(t *testing.T) {
	src := newMovingSquare(640)
	srv := newStreamServer(src, 0)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/screen/stream?width=640&fps=30&tiles=1&stamp=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var canvas *image.RGBA
	last := -1
	for i := 0; i < 8; i++ {
		var head [4]byte
		io.ReadFull(resp.Body, head[:])
		msg := make([]byte, binary.BigEndian.Uint32(head[:]))
		io.ReadFull(resp.Body, msg)
		if string(msg[:4]) != "FCT2" {
			t.Fatalf("message %d is not stamped: %q", i, msg[:4])
		}
		ms := int(binary.BigEndian.Uint32(msg[4:]))
		if ms < last {
			t.Fatalf("capture times go backwards: %d after %d", ms, last)
		}
		last = ms
		canvas = applyMessage(t, canvas, msg[8:])
	}
	if last <= 0 || last > 5000 {
		t.Fatalf("the stamps look wrong: last %d ms", last)
	}
}
