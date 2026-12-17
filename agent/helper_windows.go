package main

import (
	"crypto/subtle"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The helper is a second copy of the agent that the service starts inside the signed-in desktop session (and on the
// sign-in screen). The service itself lives in "session 0", which has no screen, so everything that needs a desktop
// (screen, mouse, keyboard, locking) is done here. It only listens on this PC's own loopback address and only answers
// requests carrying the secret the service wrote to a file only administrators and SYSTEM can read.

const (
	helperSecretFile = "helper.secret"
	helperHeader     = "X-Helper-Secret"
)

func runHelper(args []string) {
	flags := flag.NewFlagSet("helper", flag.ExitOnError)
	port := flags.Int("port", 0, "loopback port to listen on")
	flags.Parse(args)

	dir := serviceConfigDir()
	setupLogging(dir)
	raw, err := os.ReadFile(filepath.Join(dir, helperSecretFile))
	if err != nil {
		log.Fatalf("helper: cannot read its secret: %v", err)
	}
	secret := strings.TrimSpace(string(raw))
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatalf("helper: %v", err)
	}
	log.Printf("helper: running in session %d on port %d", currentSessionID(), *port)
	srv := &http.Server{
		Handler:           helperHandler(secret, services{pw: osPower{}, scr: osScreen{}, in: osInput{}, clip: osClipboard{}}),
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	log.Fatal(srv.Serve(ln))
}

// helperHandler serves the three things that need a desktop: /screen, /input and /lock.
func helperHandler(secret string, svc services) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/screen", screenHandler(svc.scr))
	mux.Handle("/screen/stream", streamHandler(svc.scr))
	mux.Handle("/screen/ack", ackHandler())
	mux.Handle("/input", inputHandler(svc.in))
	mux.Handle("/clipboard", clipboardHandler(svc.clip))
	mux.HandleFunc("/lock", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		if err := svc.pw.Do("lock"); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	return requireSecret(secret, mux)
}

func requireSecret(secret string, next http.Handler) http.Handler {
	want := []byte(secret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(helperHeader)), want) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
