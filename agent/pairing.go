package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"strconv"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// pairingLink is what the QR code holds: everything the phone needs to add this PC without typing. Because the phone
// reads it straight off this PC's screen, the certificate fingerprint in it is trustworthy, so the phone does not need
// to ask the user to compare fingerprints. It contains the token, so it must only be shown to someone at the PC.
func pairingLink(name string, hosts []string, port int, token, fingerprint string) string {
	q := url.Values{}
	q.Set("v", "1")
	q.Set("name", name)
	for _, h := range hosts {
		q.Add("host", h)
	}
	q.Set("port", strconv.Itoa(port))
	q.Set("token", token)
	q.Set("fp", fingerprint)
	return "fullcontrol://pair?" + q.Encode()
}

// qrMatrix returns the QR code as rows of modules (true = dark), including the blank border scanners need.
func qrMatrix(text string) ([][]bool, error) {
	q, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	return q.Bitmap(), nil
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
