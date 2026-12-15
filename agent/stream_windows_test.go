package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The real screen through the real stream handler, while the mouse pointer keeps moving so every picture differs: how
// many pictures a second does a client get? (A CI runner has a small virtual screen and a slow CPU, so the bar is low;
// the log line shows the actual figure.)
func TestRealStreamSpeed(t *testing.T) { realStreamSpeed(t, "") }

// The same with partial pictures (tiles=1): a moving pointer changes only a small rectangle, so messages are tiny.
func TestRealStreamSpeedWithTiles(t *testing.T) { realStreamSpeed(t, "&tiles=1") }

func realStreamSpeed(t *testing.T, extra string) {
	if _, err := (osScreen{}).Capture(1280); err != nil {
		t.Skipf("no screen available here: %v", err)
	}
	srv := httptest.NewServer(streamHandler(osScreen{}))
	defer srv.Close()

	setCursor := user32.NewProc("SetCursorPos")
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			setCursor.Call(uintptr(100+(i*7)%600), uintptr(200+(i*3)%300))
			time.Sleep(10 * time.Millisecond)
		}
	}()

	resp, err := http.Get(srv.URL + "?width=1280&quality=60&fps=30" + extra)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", err, resp)
	}
	defer resp.Body.Close()
	const seconds = 3
	widths := readFrames(t, resp.Body, seconds*time.Second)
	fps := float64(len(widths)) / seconds
	t.Logf("real screen stream%s: %d messages in %d s = %.1f a second", extra, len(widths), seconds, fps)
	if fps < 10 {
		t.Fatalf("only %.1f pictures a second", fps)
	}
}
