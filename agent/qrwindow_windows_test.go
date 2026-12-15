package main

import (
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// Opens the real pairing window on the runner's desktop, takes a screenshot of it (kept for review when FC_QR_SHOT is
// set), then closes it the way a user would and checks the window loop ends.
func TestPairingWindowOpensAndCloses(t *testing.T) {
	link := pairingLink("TEST-PC", []string{"192.168.1.5", "100.101.102.103"}, 8443, strings.Repeat("a1", 32), strings.Repeat("b2", 32))
	m, err := qrMatrix(link)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- showQRWindow("FullControl: add this PC", "Installed. The agent is a Windows service.\n\nOn the phone: FullControl > Add a PC > Scan QR code.\nAnyone who scans this can control this PC, so close it when done.", m)
	}()

	findWindow := user32.NewProc("FindWindowW")
	var hwnd uintptr
	for i := 0; i < 50 && hwnd == 0; i++ {
		time.Sleep(100 * time.Millisecond)
		hwnd, _, _ = findWindow.Call(uintptr(unsafe.Pointer(utf16Ptr("FullControlPairing"))), 0)
	}
	if hwnd == 0 {
		t.Fatal("the pairing window never appeared")
	}
	time.Sleep(700 * time.Millisecond) // let it paint
	if path := os.Getenv("FC_QR_SHOT"); path != "" {
		img, err := osScreen{}.Capture()
		if err != nil {
			t.Fatal(err)
		}
		f, _ := os.Create(path)
		jpeg.Encode(f, img, &jpeg.Options{Quality: 90})
		f.Close()
	}
	user32.NewProc("PostMessageW").Call(hwnd, 0x0010 /* WM_CLOSE */, 0, 0)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the window did not close")
	}
}
