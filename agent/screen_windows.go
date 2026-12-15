package main

import (
	"errors"
	"image"
	"syscall"
	"unsafe"
)

var (
	gdi32                      = syscall.NewLazyDLL("gdi32.dll")
	procSetProcessDPIAware     = user32.NewProc("SetProcessDPIAware")
	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procGetDC                  = user32.NewProc("GetDC")
	procReleaseDC              = user32.NewProc("ReleaseDC")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
)

const (
	smCxScreen = 0
	smCyScreen = 1
	srcCopy    = 0x00CC0020
	captureBlt = 0x40000000 // include layered (transparent) windows
)

type bitmapInfoHeader struct {
	Size          uint32
	Width, Height int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type point struct{ X, Y int32 }

func init() {
	// Without this, Windows reports a scaled-down screen size on high-DPI displays and the picture comes out cropped.
	procSetProcessDPIAware.Call()
}

// osScreen copies the primary monitor with GDI. It works in the signed-in user's session (which is why the agent runs
// as a normal program, not a service). It sees nothing of the lock screen or UAC prompts.
type osScreen struct{}

func (osScreen) Supported() bool { return true }

func (osScreen) Capture() (*image.RGBA, error) {
	var img *image.RGBA
	var capErr error
	if err := withInputDesktop(func() { img, capErr = capture() }); err != nil {
		return nil, err
	}
	return img, capErr
}

func capture() (*image.RGBA, error) {
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	h, _, _ := procGetSystemMetrics.Call(smCyScreen)
	if w == 0 || h == 0 {
		return nil, errors.New("no screen found")
	}
	width, height := int(w), int(h)

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, errors.New("cannot reach the screen (is the PC locked?)")
	}
	defer procReleaseDC.Call(0, screenDC)
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, errors.New("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(memDC)
	bitmap, _, _ := procCreateCompatibleBitmap.Call(screenDC, w, h)
	if bitmap == 0 {
		return nil, errors.New("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(bitmap)

	old, _, _ := procSelectObject.Call(memDC, bitmap)
	ok, _, _ := procBitBlt.Call(memDC, 0, 0, w, h, screenDC, 0, 0, srcCopy|captureBlt)
	// GetDIBits needs the bitmap to be out of the DC.
	procSelectObject.Call(memDC, old)
	if ok == 0 {
		return nil, errors.New("copying the screen failed (is the PC locked?)")
	}

	header := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: int32(width), Height: -int32(height), Planes: 1, BitCount: 32}
	pixels := make([]byte, width*height*4)
	lines, _, _ := procGetDIBits.Call(memDC, bitmap, 0, uintptr(height), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header)), 0)
	if lines == 0 {
		return nil, errors.New("reading the screen pixels failed")
	}

	// Windows gives BGRA with no alpha; the picture wants RGBA.
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(pixels); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pixels[i+2], pixels[i+1], pixels[i], 255
	}

	var p point
	if r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); r != 0 {
		drawCursor(img, int(p.X), int(p.Y))
	}
	return img, nil
}
