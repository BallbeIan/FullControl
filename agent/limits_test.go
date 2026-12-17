package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// blockingShell holds every command until released, to fill the slots.
type blockingShell struct{ release chan struct{} }

func (blockingShell) Supported() bool { return true }
func (b blockingShell) Run(command, shellName string, timeout time.Duration) shellResult {
	<-b.release
	return shellResult{Output: "done"}
}

func TestOnlyAFewCommandsRunAtOnce(t *testing.T) {
	sh := blockingShell{release: make(chan struct{})}
	srv := httptest.NewServer(runHandler(sh))
	defer srv.Close()
	post := func() int {
		resp, err := http.Post(srv.URL, "application/json", strings.NewReader(`{"command":"x"}`))
		if err != nil {
			t.Error(err)
			return 0
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	codes := make(chan int, cap(runSlots))
	for i := 0; i < cap(runSlots); i++ {
		go func() { codes <- post() }()
	}
	deadline := time.Now().Add(3 * time.Second)
	for len(runSlots) < cap(runSlots) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := post(); got != http.StatusTooManyRequests {
		t.Errorf("a command beyond the limit got status %d, want 429", got)
	}
	close(sh.release)
	for i := 0; i < cap(runSlots); i++ {
		if c := <-codes; c != 200 {
			t.Errorf("a command within the limit got status %d", c)
		}
	}
	if got := post(); got != 200 {
		t.Errorf("after the others finished, a command got status %d", got)
	}
}
