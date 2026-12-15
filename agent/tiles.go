package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
)

// Partial pictures. A desktop mostly stays the same from one picture to the next (a menu opens, a cursor moves), so
// instead of a whole new JPEG each time the agent can send only the rectangle that changed. A client asks for this with
// `tiles=1`; it then gets, per message, either a whole JPEG (starts with FF D8: replaces everything) or a tile packet:
//
//	"FCT1"  u16 width  u16 height  u16 count   then count times:  u16 x  u16 y  u16 w  u16 h  u32 length  <JPEG bytes>
//
// (all numbers big-endian; width and height are the size of the whole picture the rectangles belong to). A packet with
// count 0 means "nothing changed" and doubles as a heartbeat. Clients that don't ask get whole JPEGs as before.

const (
	tileMagic = "FCT1"
	// blockSize aligns changed rectangles to JPEG's 16x16 units, so the edges of a rectangle blend into the picture.
	blockSize = 16
	// A changed rectangle covering more than this share of the picture is not worth it: send the whole picture.
	wholeShare = 0.6
)

// changedRect returns the smallest block-aligned rectangle that contains every pixel that differs between a and b
// (images of the same size), and false if they are identical.
func changedRect(a, b *image.RGBA) (image.Rectangle, bool) {
	w, h := b.Bounds().Dx(), b.Bounds().Dy()
	minX, minY, maxX, maxY := w, h, -1, -1
	for y := 0; y < h; y++ {
		ra := a.Pix[y*a.Stride : y*a.Stride+w*4]
		rb := b.Pix[y*b.Stride : y*b.Stride+w*4]
		if bytes.Equal(ra, rb) {
			continue
		}
		first := 0
		for first < w && *(*[4]byte)(ra[first*4:]) == *(*[4]byte)(rb[first*4:]) {
			first++
		}
		last := w - 1
		for last > first && *(*[4]byte)(ra[last*4:]) == *(*[4]byte)(rb[last*4:]) {
			last--
		}
		minX, maxX = min(minX, first), max(maxX, last)
		minY = min(minY, y)
		maxY = y
	}
	if maxX < 0 {
		return image.Rectangle{}, false
	}
	return image.Rect(minX/blockSize*blockSize, minY/blockSize*blockSize,
		min(w, (maxX/blockSize+1)*blockSize), min(h, (maxY/blockSize+1)*blockSize)), true
}

// tilePacket builds a tile packet for `rect` of img (no rectangle at all when rect is empty).
func tilePacket(img *image.RGBA, rect image.Rectangle, quality int) ([]byte, error) {
	var out bytes.Buffer
	out.WriteString(tileMagic)
	var u16 [2]byte
	put := func(v int) { binary.BigEndian.PutUint16(u16[:], uint16(v)); out.Write(u16[:]) }
	put(img.Bounds().Dx())
	put(img.Bounds().Dy())
	if rect.Empty() {
		put(0)
		return out.Bytes(), nil
	}
	var part bytes.Buffer
	if err := jpeg.Encode(&part, img.SubImage(rect), &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	put(1)
	put(rect.Min.X)
	put(rect.Min.Y)
	put(rect.Dx())
	put(rect.Dy())
	var u32 [4]byte
	binary.BigEndian.PutUint32(u32[:], uint32(part.Len()))
	out.Write(u32[:])
	out.Write(part.Bytes())
	return out.Bytes(), nil
}

// copyImage keeps what was last sent, so the next picture can be compared with it.
func copyImage(dst, src *image.RGBA) *image.RGBA {
	if dst == nil || dst.Bounds() != src.Bounds() {
		dst = image.NewRGBA(src.Bounds())
	}
	copy(dst.Pix, src.Pix)
	return dst
}
