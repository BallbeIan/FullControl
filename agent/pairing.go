package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"
	"strings"

	"github.com/makiuchi-d/gozxing"
	zxqr "github.com/makiuchi-d/gozxing/qrcode"
	"rsc.io/qr"
)

// pairingCode is what the QR code holds: everything the phone needs to add this PC without typing, in one line:
//
//	FC1/<token>/<certificate fingerprint>/<port>/<address>[/<address>...]
//
// It is written in capitals and uses only the characters QR's compact "alphanumeric" mode has (digits, A-Z, "." and
// "/"), which makes the code much smaller and simpler than ordinary text would, and so far easier for a camera to read.
// Because the phone reads it straight off this PC's screen, the fingerprint in it is trustworthy and the user does not
// compare fingerprints by eye. It contains the token, so it must only be shown to someone at the PC.
func pairingCode(hosts []string, port int, token, fingerprint string) string {
	parts := []string{"FC1", token, fingerprint, strconv.Itoa(port)}
	parts = append(parts, hosts...)
	return strings.ToUpper(strings.Join(parts, "/"))
}

// qrMatrix returns the QR code as rows of modules (true = dark), including the blank border scanners need.
//
// Some codes, with no mistake in them, are hard for a scanner to find or read (random data now and then looks like part
// of the corner markers). The token never changes, so such a code would fail for ever. So every candidate is read back
// with a Go port of the zxing decoder (the one the phone app uses); if it can't be read, the next error-correction level
// is tried, which gives a different pattern.
func qrMatrix(text string) ([][]bool, error) {
	var first [][]bool
	for _, level := range []qr.Level{qr.M, qr.Q, qr.L, qr.H} {
		code, err := qr.Encode(text, level)
		if err != nil {
			return nil, err
		}
		const border = 4 // modules of blank space around the code, as the QR standard requires
		n := code.Size + 2*border
		m := make([][]bool, n)
		for y := range m {
			m[y] = make([]bool, n)
			for x := range m[y] {
				m[y][x] = code.Black(x-border, y-border)
			}
		}
		if first == nil {
			first = m
		}
		if readsBack(m, text) {
			return m, nil
		}
	}
	return first, nil // none verified (very unlikely): the first is still a valid code
}

// readsBack draws the code the way a screen would show it and tries to read it with a decoder.
func readsBack(m [][]bool, want string) bool {
	img := image.NewGray(image.Rect(0, 0, (len(m)+10)*4, (len(m)+10)*4)) // a margin like a camera picture has
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(20, 20, 20+len(m)*4, 20+len(m)*4), qrImage(m, 4), image.Point{}, draw.Src)
	bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return false
	}
	result, err := zxqr.NewQRCodeReader().Decode(bitmap, nil)
	return err == nil && result.GetText() == want
}

// qrImage draws the matrix black on white with each module `scale` pixels wide.
func qrImage(m [][]bool, scale int) *image.Gray {
	n := len(m)
	img := image.NewGray(image.Rect(0, 0, n*scale, n*scale))
	for y := 0; y < n*scale; y++ {
		for x := 0; x < n*scale; x++ {
			if m[y/scale][x/scale] {
				img.SetGray(x, y, color.Gray{0})
			} else {
				img.SetGray(x, y, color.Gray{255})
			}
		}
	}
	return img
}

func qrPNG(m [][]bool, scale int) ([]byte, error) {
	var b bytes.Buffer
	err := png.Encode(&b, qrImage(m, scale))
	return b.Bytes(), err
}

// qrText draws the code with block characters for a terminal (two rows of modules per line). Light modules are drawn
// as filled blocks, which is right for the usual dark terminal: dark modules appear dark on a light square.
func qrText(m [][]bool) string {
	var sb strings.Builder
	dark := func(y, x int) bool { return y < len(m) && m[y][x] }
	for y := 0; y < len(m); y += 2 {
		for x := range m[y] {
			switch top, bottom := dark(y, x), dark(y+1, x); {
			case !top && !bottom:
				sb.WriteString("█")
			case top && bottom:
				sb.WriteString(" ")
			case top:
				sb.WriteString("▄")
			default:
				sb.WriteString("▀")
			}
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// pairingText is the fallback for typing it in by hand.
func pairingText(name string, hosts []string, port int, token, fingerprint string) string {
	return fmt.Sprintf("Name: %s\nAddress: %s\nPort: %d\nToken: %s\nCertificate SHA-256: %s",
		name, strings.Join(hosts, " or "), port, token, fingerprint)
}
