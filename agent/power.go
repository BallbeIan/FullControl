package main

import (
	"log"
	"net/http"
	"strings"
	"time"
)

// power does the real work behind /power/<action>. Windows has one (power_windows.go); other systems have none.
type power interface {
	Supported() bool
	Do(action string) error
}

var powerActions = map[string]bool{"lock": true, "sleep": true, "restart": true, "shutdown": true}

// dryRunPower only logs, so the whole chain from the phone can be tried without switching anything off.
type dryRunPower struct{}

func (dryRunPower) Supported() bool { return true }
func (dryRunPower) Do(action string) error {
	log.Printf("power: %s (dry run, nothing done)", action)
	return nil
}

// powerHandler serves POST /power/<lock|sleep|restart|shutdown>. It answers first and acts after [delay], because
// restart, shutdown and sleep would otherwise cut the connection before the phone gets its reply.
func powerHandler(p power, delay time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.TrimPrefix(r.URL.Path, "/power/")
		if !powerActions[action] {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		if !p.Supported() {
			http.Error(w, "power actions are not supported on this PC", http.StatusNotImplemented)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "action": action})
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		go func() {
			time.Sleep(delay)
			log.Printf("power: %s", action)
			if err := p.Do(action); err != nil {
				log.Printf("power: %s failed: %v", action, err)
			}
		}()
	})
}
