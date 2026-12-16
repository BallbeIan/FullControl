package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeBackend struct {
	mu        sync.Mutex
	installed bool
	calls     []string
	latest    string
	newer     bool
	failWith  error
	release   chan struct{} // when set, Install waits for it (to look at the busy state)
}

func (f *fakeBackend) record(c string) { f.mu.Lock(); f.calls = append(f.calls, c); f.mu.Unlock() }
func (f *fakeBackend) called() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, ",")
}
func (f *fakeBackend) Facts() uiFacts {
	f.mu.Lock()
	defer f.mu.Unlock()
	return uiFacts{Version: "1.5", Installed: f.installed, Running: f.installed, StateText: "running", Port: 8443, Hostname: "PC-1", Hosts: []string{"192.168.1.5"}}
}
func (f *fakeBackend) Pairing() ([]byte, []string, error) {
	if !f.Facts().Installed {
		return nil, nil, errors.New("this PC is not set up yet")
	}
	return []byte("\x89PNG fake"), []string{"192.168.1.5"}, nil
}
func (f *fakeBackend) Install() error {
	f.record("install")
	if f.release != nil {
		<-f.release
	}
	if f.failWith != nil {
		return f.failWith
	}
	f.mu.Lock()
	f.installed = true
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) Uninstall() error { f.record("uninstall"); return nil }
func (f *fakeBackend) CheckUpdate() (string, bool, error) {
	f.record("check")
	return f.latest, f.newer, nil
}
func (f *fakeBackend) StartUpdate(latest string) error { f.record("update " + latest); return nil }
func (f *fakeBackend) OpenLog() error                  { f.record("log"); return nil }
func (f *fakeBackend) RotateToken() error              { f.record("rotate"); return nil }
func (f *fakeBackend) PrepareWake() (string, error) {
	f.record("wake")
	return "Wake-on-LAN is on for Ethernet.", nil
}

type guiHarness struct {
	srv    *uiServer
	ts     *httptest.Server
	exited chan struct{}
	be     *fakeBackend
}

func newGUIHarness(t *testing.T, be *fakeBackend) *guiHarness {
	t.Helper()
	h := &guiHarness{be: be, exited: make(chan struct{}, 1)}
	h.srv = newUIServer(be, func() { h.exited <- struct{}{} })
	h.ts = httptest.NewServer(h.srv.handler())
	t.Cleanup(h.ts.Close)
	h.srv.setHost(strings.TrimPrefix(h.ts.URL, "http://"))
	return h
}

func (h *guiHarness) url(path string) string { return h.ts.URL + "/" + h.srv.secret + path }

func (h *guiHarness) get(t *testing.T, path string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(h.url(path))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (h *guiHarness) post(t *testing.T, path string) *http.Response {
	t.Helper()
	resp, err := http.Post(h.url(path), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func (h *guiHarness) state(t *testing.T) uiState {
	t.Helper()
	_, body := h.get(t, "/api/state")
	var s uiState
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return s
}

func (h *guiHarness) waitIdle(t *testing.T) uiState {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if s := h.state(t); s.Busy == "" {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("still busy")
	return uiState{}
}

func TestPageAndFontsAreServed(t *testing.T) {
	h := newGUIHarness(t, &fakeBackend{})
	resp, body := h.get(t, "/")
	if resp.StatusCode != 200 || !strings.Contains(body, "<title>FullControl</title>") {
		t.Fatalf("page: %d", resp.StatusCode)
	}
	for _, f := range []string{"/inter-regular.ttf", "/inter-semibold.ttf"} {
		if resp, body := h.get(t, f); resp.StatusCode != 200 || len(body) < 100000 {
			t.Fatalf("%s: %d, %d bytes", f, resp.StatusCode, len(body))
		}
	}
}

func TestOnlyTheWindowItselfCanReachTheServer(t *testing.T) {
	h := newGUIHarness(t, &fakeBackend{installed: true})
	status := func(req *http.Request) int {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	mk := func(method, url string) *http.Request { r, _ := http.NewRequest(method, url, nil); return r }

	if got := status(mk("GET", h.ts.URL+"/api/state")); got != 404 {
		t.Errorf("without the secret: %d", got)
	}
	if got := status(mk("GET", h.ts.URL+"/wrongsecret/api/state")); got != 404 {
		t.Errorf("with a wrong secret: %d", got)
	}
	rebind := mk("GET", h.url("/api/state"))
	rebind.Host = "evil.example:8080" // a web page that points its own name at 127.0.0.1
	if got := status(rebind); got != 404 {
		t.Errorf("a foreign Host header: %d", got)
	}
	cross := mk("POST", h.url("/api/uninstall"))
	cross.Header.Set("Origin", "https://evil.example")
	if got := status(cross); got != 404 {
		t.Errorf("a foreign Origin: %d", got)
	}
	if h.be.called() != "" {
		t.Errorf("a refused request still did something: %s", h.be.called())
	}
	if got := status(mk("GET", h.url("/api/state"))); got != 200 {
		t.Errorf("the real request: %d", got)
	}
}

func TestStateShowsTheBackendsFacts(t *testing.T) {
	h := newGUIHarness(t, &fakeBackend{installed: true})
	s := h.state(t)
	if s.Version != "1.5" || !s.Installed || !s.Running || s.Port != 8443 || s.Hostname != "PC-1" || len(s.Hosts) != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestSetUpShowsBusyThenDone(t *testing.T) {
	be := &fakeBackend{release: make(chan struct{})}
	h := newGUIHarness(t, be)
	h.post(t, "/api/install")
	deadline := time.Now().Add(2 * time.Second)
	for h.state(t).Busy == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s := h.state(t); s.Busy == "" || s.Installed {
		t.Fatalf("while setting up: %+v", s)
	}
	h.post(t, "/api/install") // a second click while busy must not start it again
	close(be.release)
	s := h.waitIdle(t)
	if !s.Installed || s.Error != "" || be.called() != "install" {
		t.Fatalf("%+v, calls %q", s, be.called())
	}
}

func TestAFailureIsShown(t *testing.T) {
	h := newGUIHarness(t, &fakeBackend{failWith: errors.New("the firewall rule could not be added")})
	h.post(t, "/api/install")
	time.Sleep(50 * time.Millisecond)
	if s := h.waitIdle(t); s.Error != "the firewall rule could not be added" {
		t.Fatalf("%+v", s)
	}
}

func TestPairingCodeNeedsASetUpPC(t *testing.T) {
	be := &fakeBackend{}
	h := newGUIHarness(t, be)
	if resp, _ := h.get(t, "/api/pairing.png"); resp.StatusCode != http.StatusConflict {
		t.Fatalf("not set up: %d", resp.StatusCode)
	}
	be.installed = true
	if resp, body := h.get(t, "/api/pairing.png"); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(body, "\x89PNG") {
		t.Fatalf("set up: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func TestUpdateFlow(t *testing.T) {
	be := &fakeBackend{installed: true, latest: "1.6", newer: true}
	h := newGUIHarness(t, be)
	if resp := h.post(t, "/api/update/install"); resp.StatusCode != http.StatusConflict {
		t.Fatalf("installing before checking: %d", resp.StatusCode)
	}
	h.post(t, "/api/update/check")
	s := h.waitIdle(t)
	if !s.Update.Checked || !s.Update.Newer || s.Update.Latest != "1.6" {
		t.Fatalf("%+v", s.Update)
	}
	h.post(t, "/api/update/install")
	select {
	case <-h.exited:
	case <-time.After(2 * time.Second):
		t.Fatal("the window did not close itself after starting the installer")
	}
	if be.called() != "check,update 1.6" {
		t.Fatalf("calls %q", be.called())
	}
}

func TestNoUpdateWhenUpToDate(t *testing.T) {
	be := &fakeBackend{installed: true, latest: "1.5", newer: false}
	h := newGUIHarness(t, be)
	h.post(t, "/api/update/check")
	s := h.waitIdle(t)
	if !s.Update.Checked || s.Update.Newer {
		t.Fatalf("%+v", s.Update)
	}
	if resp := h.post(t, "/api/update/install"); resp.StatusCode != http.StatusConflict {
		t.Fatalf("%d", resp.StatusCode)
	}
}

func TestUninstallClosesTheWindow(t *testing.T) {
	be := &fakeBackend{installed: true}
	h := newGUIHarness(t, be)
	h.post(t, "/api/uninstall")
	select {
	case <-h.exited:
	case <-time.After(2 * time.Second):
		t.Fatal("did not close")
	}
	if be.called() != "uninstall" {
		t.Fatal(be.called())
	}
}

func TestNewCodeReplacesTheTokenAndSaysSo(t *testing.T) {
	be := &fakeBackend{installed: true}
	h := newGUIHarness(t, be)
	h.post(t, "/api/rotate-token")
	s := h.waitIdle(t)
	if be.called() != "rotate" {
		t.Fatal(be.called())
	}
	if s.Error != "" || !strings.Contains(s.Note, "new pairing code") {
		t.Fatalf("state after: error=%q note=%q", s.Error, s.Note)
	}
}
