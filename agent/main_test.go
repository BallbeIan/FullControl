package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakePower struct {
	supported bool
	did       chan string
}

func (f fakePower) Supported() bool { return f.supported }
func (f fakePower) Do(action string) error {
	f.did <- action
	return nil
}

func request(t *testing.T, srv *httptest.Server, method, path, token string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// newTestServer serves the real handlers with a fake power backend and pretend everything else.
func newTestServer(p fakePower) *httptest.Server {
	svc := services{pw: p, sh: osShell{}, scr: dryRunScreen{}, in: dryRunInput{}}
	return httptest.NewServer(newHandler("secret-token-secret-token-secret-token", svc, 0))
}

const tok = "secret-token-secret-token-secret-token"

func TestPowerNeedsToken(t *testing.T) {
	f := fakePower{true, make(chan string, 1)}
	srv := newTestServer(f)
	defer srv.Close()
	for _, token := range []string{"", "wrong"} {
		if code, _ := request(t, srv, "POST", "/power/shutdown", token); code != 401 {
			t.Fatalf("token %q: got %d, want 401", token, code)
		}
	}
	select {
	case a := <-f.did:
		t.Fatalf("action %q ran without a valid token", a)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestPowerActionsRun(t *testing.T) {
	for _, action := range []string{"lock", "sleep", "restart", "shutdown"} {
		f := fakePower{true, make(chan string, 1)}
		srv := newTestServer(f)
		code, body := request(t, srv, "POST", "/power/"+action, tok)
		if code != 200 || !strings.Contains(body, action) {
			t.Fatalf("%s: got %d %q", action, code, body)
		}
		select {
		case got := <-f.did:
			if got != action {
				t.Fatalf("asked for %s, did %s", action, got)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s was never performed", action)
		}
		srv.Close()
	}
}

func TestPowerRejectsBadRequests(t *testing.T) {
	f := fakePower{true, make(chan string, 1)}
	srv := newTestServer(f)
	defer srv.Close()
	if code, _ := request(t, srv, "GET", "/power/shutdown", tok); code != 405 {
		t.Fatalf("GET: got %d, want 405", code)
	}
	if code, _ := request(t, srv, "POST", "/power/format-disk", tok); code != 404 {
		t.Fatalf("unknown action: got %d, want 404", code)
	}
	select {
	case a := <-f.did:
		t.Fatalf("action %q ran for a bad request", a)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestPowerUnsupportedIs501(t *testing.T) {
	f := fakePower{false, make(chan string, 1)}
	srv := newTestServer(f)
	defer srv.Close()
	if code, _ := request(t, srv, "POST", "/power/lock", tok); code != 501 {
		t.Fatalf("got %d, want 501", code)
	}
}

func TestInfoListsCapabilities(t *testing.T) {
	for _, supported := range []bool{true, false} {
		srv := newTestServer(fakePower{supported, make(chan string, 1)})
		_, body := request(t, srv, "GET", "/info", tok)
		var info struct{ Capabilities []string }
		if err := json.Unmarshal([]byte(body), &info); err != nil {
			t.Fatal(err)
		}
		has := map[string]bool{}
		for _, c := range info.Capabilities {
			has[c] = true
		}
		if has["power"] != supported || !has["commands"] || !has["screen"] {
			t.Fatalf("supported=%v but capabilities=%v", supported, info.Capabilities)
		}
		srv.Close()
	}
}
