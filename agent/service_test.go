package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPortIsReadFromTheServiceCommandLine(t *testing.T) {
	for line, want := range map[string]int{
		`"C:\Program Files\FullControl\fullcontrol-agent.exe" service -port 8443`: 8443,
		`"C:\x\agent.exe" service -port 18443`:                                    18443,
	} {
		if got, ok := portOf(line); !ok || got != want {
			t.Errorf("%s: got %d, %v", line, got, ok)
		}
	}
	if _, ok := portOf(`"C:\x\agent.exe" service`); ok {
		t.Error("no port on the line, but one was found")
	}
}

func TestProxyAnswers503WhenThereIsNoHelper(t *testing.T) {
	sup := &supervisor{secret: "s"}
	rec := httptest.NewRecorder()
	sup.proxy().ServeHTTP(rec, httptest.NewRequest("GET", "/screen", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "no desktop session") {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestHelperNeedsItsSecret(t *testing.T) {
	h := helperHandler("s3cret", services{pw: fakePower{true, make(chan string, 1)}, scr: dryRunScreen{}, in: dryRunInput{}})
	for _, tc := range []struct {
		secret string
		want   int
	}{{"", 401}, {"wrong", 401}, {"s3cret", 200}} {
		req := httptest.NewRequest("GET", "/screen?width=320", nil)
		if tc.secret != "" {
			req.Header.Set(helperHeader, tc.secret)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("secret %q: got %d, want %d", tc.secret, rec.Code, tc.want)
		}
	}
}

func TestHelperLocksThroughThePowerBackend(t *testing.T) {
	did := make(chan string, 1)
	h := helperHandler("s", services{pw: fakePower{true, did}, scr: dryRunScreen{}, in: dryRunInput{}})
	req := httptest.NewRequest("POST", "/lock", nil)
	req.Header.Set(helperHeader, "s")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || <-did != "lock" {
		t.Fatalf("got %d", rec.Code)
	}
}
