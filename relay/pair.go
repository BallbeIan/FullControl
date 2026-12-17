package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/makiuchi-d/gozxing"
	zxqr "github.com/makiuchi-d/gozxing/qrcode"
	"rsc.io/qr"
)

// pairingCode is what the QR code holds, in the same one-line capitals form the agent uses (so it makes a small, easy code), with the
// prefix FW1 instead of FC1 so the app knows it is a wake relay:
//
//	FW1/<token>/<certificate fingerprint>/<port>/<address>[/<address>...]
func pairingCode(hosts []string, port int, token, fingerprint string) string {
	parts := []string{"FW1", token, fingerprint, strconv.Itoa(port)}
	parts = append(parts, hosts...)
	return strings.ToUpper(strings.Join(parts, "/"))
}

var hostName = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.-]{0,61}$`)

// localHosts are the addresses the phone may find this machine at: every IPv4 address (including Tailscale's) and its name.
func localHosts() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() && !ipn.IP.IsLinkLocalUnicast() {
			out = append(out, ipn.IP.String())
		}
	}
	if h, err := os.Hostname(); err == nil && hostName.MatchString(h) {
		out = append(out, h)
	}
	return out
}

func pair(dir string, port int) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	token, err := loadOrCreateToken(filepath.Join(dir, "token.txt"))
	if err != nil {
		return err
	}
	_, fp, err := loadOrCreateCert(dir)
	if err != nil {
		return err
	}
	code := pairingCode(localHosts(), port, token, fp)
	m, err := qrMatrix(code)
	if err != nil {
		return err
	}
	fmt.Println("In the FullControl app: This app > Wake relay > Scan QR code, then point the camera at this:")
	fmt.Println()
	fmt.Println(qrText(m))
	fmt.Println("The code contains the relay's secret token. Show it only to your own phone. To change it: fullcontrol-relay new-token")
	return nil
}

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
