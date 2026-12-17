package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func post(t *testing.T, srv *httptest.Server, path, token, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	return resp.StatusCode, buf.String()
}

// ---- commands (these run the real cmd.exe) ----

func TestRunNeedsToken(t *testing.T) {
	srv := newTestServer(fakePower{true, make(chan string, 1)})
	defer srv.Close()
	if code, _ := post(t, srv, "/run", "", `{"command":"echo hi"}`); code != 401 {
		t.Fatalf("no token: got %d, want 401", code)
	}
}

func TestRunReturnsOutputAndExitCode(t *testing.T) {
	srv := newTestServer(fakePower{true, make(chan string, 1)})
	defer srv.Close()

	code, body := post(t, srv, "/run", tok, `{"command":"echo hello from the agent"}`)
	if code != 200 || !strings.Contains(body, "hello from the agent") || !strings.Contains(body, `"exitCode":0`) {
		t.Fatalf("echo: got %d %s", code, body)
	}
	code, body = post(t, srv, "/run", tok, `{"command":"exit 3"}`)
	if code != 200 || !strings.Contains(body, `"exitCode":3`) {
		t.Fatalf("exit 3: got %d %s", code, body)
	}
	// stderr is captured too
	_, body = post(t, srv, "/run", tok, `{"command":"this-is-not-a-command"}`)
	if !strings.Contains(strings.ToLower(body), "not recognized") {
		t.Fatalf("unknown command output: %s", body)
	}
}

func TestRunTimesOut(t *testing.T) {
	srv := newTestServer(fakePower{true, make(chan string, 1)})
	defer srv.Close()
	code, body := post(t, srv, "/run", tok, `{"command":"ping -n 20 127.0.0.1","timeoutSeconds":1}`)
	if code != 200 || !strings.Contains(body, `"timedOut":true`) {
		t.Fatalf("got %d %s", code, body)
	}
}

func TestRunRejectsBadRequests(t *testing.T) {
	srv := newTestServer(fakePower{true, make(chan string, 1)})
	defer srv.Close()
	for _, body := range []string{``, `not json`, `{"command":"   "}`, `{"command":"dir","shell":"bash"}`} {
		if code, _ := post(t, srv, "/run", tok, body); code != 400 {
			t.Fatalf("body %q: got %d, want 400", body, code)
		}
	}
	if code, _ := request(t, srv, "GET", "/run", tok); code != 405 {
		t.Fatalf("GET: got %d, want 405", code)
	}
}

func TestDryRunShellDoesNotRun(t *testing.T) {
	res := dryRunShell{}.Run("format c:", "cmd", 0)
	if !strings.Contains(res.Output, "not run") || res.ExitCode != 0 {
		t.Fatalf("got %+v", res)
	}
}

// ---- screen ----

func TestScreenReturnsAScaledJPEG(t *testing.T) {
	srv := newTestServer(fakePower{true, make(chan string, 1)})
	defer srv.Close()
	code, body := request(t, srv, "GET", "/screen?width=640&quality=50", tok)
	if code != 200 {
		t.Fatalf("got %d", code)
	}
	img, err := jpeg.Decode(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 360 {
		t.Fatalf("got %v, want 640x360", img.Bounds())
	}
	if code, _ := request(t, srv, "GET", "/screen", ""); code != 401 {
		t.Fatalf("no token: got %d, want 401", code)
	}
}

func TestScaleKeepsColourAndShape(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = 200, 100, 50, 255
	}
	for _, w := range []int{1280, 960, 480} {
		dst := scaleTo(src, w)
		if dst.Bounds().Dx() != w || dst.Bounds().Dy() != 1080*w/1920 {
			t.Fatalf("width %d: got %v", w, dst.Bounds())
		}
		if c := dst.RGBAAt(w/2, dst.Bounds().Dy()/2); c != (color.RGBA{200, 100, 50, 255}) {
			t.Fatalf("width %d: colour changed to %v", w, c)
		}
	}
	// a picture that is already small enough is left alone
	if got := scaleTo(src, 3000); got.Bounds().Dx() != 1920 {
		t.Fatalf("got %v", got.Bounds())
	}
}

func TestCursorIsDrawnInsideThePicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 50, 50))
	drawCursor(img, 10, 10)
	if img.RGBAAt(10, 10) != (color.RGBA{0, 0, 0, 255}) {
		t.Fatal("arrow tip not drawn")
	}
	drawCursor(img, 48, 48) // partly off the edge: must not panic
	drawCursor(img, -5, -5)
}

// ---- input ----

func TestInputValidation(t *testing.T) {
	good := []inputEvent{
		{Type: "click", X: 0.5, Y: 0.5},
		{Type: "click", X: 0, Y: 1, Button: "right", Double: true},
		{Type: "down", X: 0.2, Y: 0.3},
		{Type: "move", X: 0.4, Y: 0.3},
		{Type: "up", X: 0.4, Y: 0.3, Button: "left"},
		{Type: "move", X: 0.1, Y: 0.9},
		{Type: "scroll", DY: -3},
		{Type: "text", Text: "héllo ✓"},
		{Type: "key", Key: "enter"},
		{Type: "key", Key: "c", Modifiers: []string{"ctrl"}},
		{Type: "key", Key: "f5"},
	}
	for _, e := range good {
		if err := e.validate(); err != nil {
			t.Errorf("%+v should be valid: %v", e, err)
		}
	}
	bad := []inputEvent{
		{Type: "click", X: 1.5, Y: 0.5},
		{Type: "click", X: 0.5, Y: -0.1},
		{Type: "click", X: 0.5, Y: 0.5, Button: "side"},
		{Type: "scroll"},
		{Type: "scroll", DY: 500},
		{Type: "text"},
		{Type: "text", Text: strings.Repeat("a", 2001)},
		{Type: "key", Key: "launch-missiles"},
		{Type: "key", Key: "c", Modifiers: []string{"super"}},
		{Type: "explode"},
		{},
	}
	for _, e := range bad {
		if err := e.validate(); err == nil {
			t.Errorf("%+v should be rejected", e)
		}
	}
}

func TestInputEndpoint(t *testing.T) {
	srv := newTestServer(fakePower{true, make(chan string, 1)})
	defer srv.Close()
	if code, _ := post(t, srv, "/input", "", `{"type":"click","x":0.5,"y":0.5}`); code != 401 {
		t.Fatalf("no token: got %d, want 401", code)
	}
	if code, body := post(t, srv, "/input", tok, `{"type":"click","x":0.5,"y":0.5}`); code != 200 || !strings.Contains(body, "true") {
		t.Fatalf("click: got %d %s", code, body)
	}
	for _, body := range []string{`{"type":"click","x":2,"y":0}`, `{"type":"nope"}`, `garbage`} {
		if code, _ := post(t, srv, "/input", tok, body); code != 400 {
			t.Fatalf("body %s: got %d, want 400", body, code)
		}
	}
}
