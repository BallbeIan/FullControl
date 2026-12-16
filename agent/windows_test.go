package main

import (
	"testing"
	"unsafe"
)

// Smoke tests of the real Windows calls. They need a desktop session, so they skip (rather than fail) where Windows
// says there is none, e.g. on a locked screen.

func TestRealScreenCapture(t *testing.T) {
	img, err := osScreen{}.Capture(1280)
	if err != nil {
		t.Skipf("no screen available here: %v", err)
	}
	b := img.Bounds()
	if b.Dx() < 100 || b.Dy() < 100 {
		t.Fatalf("screen only %v", b)
	}
	// a fully black picture means the copy silently failed
	var sum int
	for i := 0; i < len(img.Pix); i += 997 {
		sum += int(img.Pix[i])
	}
	if sum == 0 {
		t.Log("warning: the captured screen is completely black")
	}
	t.Logf("captured %dx%d", b.Dx(), b.Dy())
}

func TestRealMouseMove(t *testing.T) {
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	h, _, _ := procGetSystemMetrics.Call(smCyScreen)
	if err := (osInput{}).Do(inputEvent{Type: "move", X: 0.25, Y: 0.75}); err != nil {
		t.Skipf("Windows refused input here: %v", err)
	}
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	wantX, wantY := int32(float64(w)*0.25), int32(float64(h)*0.75)
	if abs(p.X-wantX) > 3 || abs(p.Y-wantY) > 3 {
		t.Fatalf("cursor at %d,%d, wanted about %d,%d", p.X, p.Y, wantX, wantY)
	}
}

func TestInputStructSizes(t *testing.T) {
	if unsafe.Sizeof(mouseInput{}) != 40 || unsafe.Sizeof(keyInput{}) != 40 {
		t.Fatal("INPUT structures must be 40 bytes on 64-bit Windows")
	}
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func TestRealDragHoldsAndReleasesTheButton(t *testing.T) {
	asyncKey := user32.NewProc("GetAsyncKeyState")
	held := func() bool { r, _, _ := asyncKey.Call(0x01); return r&0x8000 != 0 } // VK_LBUTTON
	if err := (osInput{}).Do(inputEvent{Type: "down", X: 0.3, Y: 0.3}); err != nil {
		t.Skipf("Windows refused input here: %v", err)
	}
	defer (osInput{}).Do(inputEvent{Type: "up", X: 0.3, Y: 0.3}) // never leave the runner with a button stuck
	if !held() {
		t.Skip("this session does not report the button state")
	}
	if err := (osInput{}).Do(inputEvent{Type: "move", X: 0.5, Y: 0.5}); err != nil || !held() {
		t.Fatalf("the button must stay down while moving (err %v)", err)
	}
	if err := (osInput{}).Do(inputEvent{Type: "up", X: 0.6, Y: 0.5}); err != nil {
		t.Fatal(err)
	}
	if held() {
		t.Error("the button is still down after up")
	}
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	if abs(p.X-int32(float64(w)*0.6)) > 3 {
		t.Errorf("the pointer ended at x=%d, wanted about 60%% of %d", p.X, w)
	}
}
