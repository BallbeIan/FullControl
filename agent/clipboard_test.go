package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func clipDo(h http.Handler, method, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, "/clipboard", strings.NewReader(body)))
	return rec
}

func TestClipboardRoundTrip(t *testing.T) {
	h := clipboardHandler(&dryRunClipboard{})
	if rec := clipDo(h, "POST", `{"text":"héllo\nwörld 🙂"}`); rec.Code != 200 {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	rec := clipDo(h, "GET", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"text":"héllo\nwörld 🙂"`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
}

func TestClipboardRefusesTooMuchAndBadRequests(t *testing.T) {
	h := clipboardHandler(&dryRunClipboard{})
	if rec := clipDo(h, "POST", `{"text":"`+strings.Repeat("a", maxClipboard+1)+`"}`); rec.Code != 413 {
		t.Errorf("long text: %d", rec.Code)
	}
	if rec := clipDo(h, "POST", `nonsense`); rec.Code != 400 {
		t.Errorf("bad json: %d", rec.Code)
	}
	if rec := clipDo(h, "DELETE", ""); rec.Code != 405 {
		t.Errorf("delete: %d", rec.Code)
	}
	if rec := clipDo(clipboardHandler(nil), "GET", ""); rec.Code != 501 {
		t.Errorf("no clipboard: %d", rec.Code)
	}
}

func TestClipboardReadIsCutAtACharacter(t *testing.T) {
	c := &dryRunClipboard{}
	c.Set(strings.Repeat("a", maxClipboard-1) + "🙂🙂")
	rec := clipDo(clipboardHandler(c), "GET", "")
	if !strings.Contains(rec.Body.String(), `"truncated":true`) || strings.Contains(rec.Body.String(), "�") {
		t.Fatalf("got %d bytes, truncated flag missing or a character was split", rec.Body.Len())
	}
}

func TestNewlineConversion(t *testing.T) {
	if got := windowsNewlines("a\nb\r\nc"); got != "a\r\nb\r\nc" {
		t.Errorf("got %q", got)
	}
	if got := phoneNewlines("a\r\nb"); got != "a\nb" {
		t.Errorf("got %q", got)
	}
}

func TestClipboardIsListedAsACapability(t *testing.T) {
	caps := services{pw: dryRunPower{}, sh: dryRunShell{}, scr: dryRunScreen{}, in: dryRunInput{}, clip: &dryRunClipboard{}}.capabilities()
	found := false
	for _, c := range caps {
		found = found || c == "clipboard"
	}
	if !found {
		t.Fatalf("capabilities %v", caps)
	}
}
