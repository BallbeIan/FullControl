package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The FullControl app window on the PC. The window itself (gui_windows.go) is a browser view that shows a page served by
// this program on a random local port. Everything the page does goes through the small API below, which is only reachable
// from this PC, only with the secret that is part of every address, and only with the right Host header.

//go:embed uiassets/index.html
var uiIndex []byte

//go:embed uiassets/inter-regular.ttf
var uiFontRegular []byte

//go:embed uiassets/inter-semibold.ttf
var uiFontSemibold []byte

// uiBackend is what the window can do. gui_windows.go implements it for real; tests use a fake.
type uiBackend interface {
	// Facts about this PC and the service.
	Facts() uiFacts
	// Pairing is the QR code (PNG) and the addresses the phone can use. It needs the token, so it needs administrator rights.
	Pairing() (png []byte, hosts []string, err error)
	Install() error
	// Uninstall starts removing the agent; the program then closes itself.
	Uninstall() error
	CheckUpdate() (latest string, newer bool, err error)
	// StartUpdate downloads the release and starts its installer; the program then closes itself.
	StartUpdate(latest string) error
	OpenLog() error
	// PrepareWake switches on what Windows needs to be woken by a Wake-on-LAN packet and says what it did.
	PrepareWake() (report string, err error)
	// RotateToken replaces the pairing token: every paired phone is disconnected and has to scan the new code.
	RotateToken() error
}

type uiFacts struct {
	Version   string   `json:"version"`
	Installed bool     `json:"installed"`
	Running   bool     `json:"running"`
	StateText string   `json:"stateText"`
	Port      int      `json:"port"`
	Hostname  string   `json:"hostname"`
	Hosts     []string `json:"hosts"`
}

type uiUpdate struct {
	Checked bool   `json:"checked"`
	Latest  string `json:"latest"`
	Newer   bool   `json:"newer"`
	Error   string `json:"error"`
}

type uiState struct {
	uiFacts
	Note   string   `json:"note"`  // what the last action reported (not an error)
	Busy   string   `json:"busy"`  // what is going on right now ("Setting up…"), empty if nothing
	Error  string   `json:"error"` // why the last action failed
	Update uiUpdate `json:"update"`
}

type uiServer struct {
	backend uiBackend
	secret  string
	onExit  func() // called (once) when an action means the program should close, e.g. an update was started

	mu       sync.Mutex
	busy     string
	lastErr  string
	note     string
	update   uiUpdate
	lastSeen time.Time
	host     string // the only Host header accepted, once known
}

func newUIServer(b uiBackend, onExit func()) *uiServer {
	var raw [16]byte
	rand.Read(raw[:])
	return &uiServer{backend: b, secret: hex.EncodeToString(raw[:]), onExit: onExit, lastSeen: time.Now()}
}

// idleFor is how long no request has come from the page: when it is long, the window has been closed.
func (s *uiServer) idleFor() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.lastSeen)
}

func (s *uiServer) setHost(h string) { s.mu.Lock(); s.host = h; s.mu.Unlock() }

func (s *uiServer) state() uiState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return uiState{uiFacts: s.backend.Facts(), Busy: s.busy, Error: s.lastErr, Note: s.note, Update: s.update}
}

// run does a long action in the background: the page sees Busy while it runs and Error if it fails.
func (s *uiServer) run(what string, f func() error) bool {
	s.mu.Lock()
	if s.busy != "" {
		s.mu.Unlock()
		return false
	}
	s.busy, s.lastErr = what, ""
	s.mu.Unlock()
	go func() {
		err := f()
		s.mu.Lock()
		s.busy = ""
		if err != nil {
			s.lastErr = err.Error()
		}
		s.mu.Unlock()
	}()
	return true
}

func (s *uiServer) handler() http.Handler {
	prefix := "/" + s.secret
	mux := http.NewServeMux()
	serve := func(path, contentType string, data []byte) {
		mux.HandleFunc("GET "+prefix+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Cache-Control", "no-store")
			w.Write(data)
		})
	}
	serve("/", "text/html; charset=utf-8", uiIndex)
	serve("/inter-regular.ttf", "font/ttf", uiFontRegular)
	serve("/inter-semibold.ttf", "font/ttf", uiFontSemibold)
	api := func(method, path string, f func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(method+" "+prefix+"/api/"+path, f)
	}
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(v)
	}
	api("GET", "state", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.state()) })
	api("GET", "pairing.png", func(w http.ResponseWriter, r *http.Request) {
		png, _, err := s.backend.Pairing()
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(png)
	})
	api("POST", "install", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"started": s.run("Setting up this PC…", s.backend.Install)})
	})
	api("POST", "uninstall", func(w http.ResponseWriter, r *http.Request) {
		started := s.run("Removing FullControl…", func() error {
			if err := s.backend.Uninstall(); err != nil {
				return err
			}
			s.onExit()
			return nil
		})
		writeJSON(w, map[string]bool{"started": started})
	})
	api("POST", "update/check", func(w http.ResponseWriter, r *http.Request) {
		started := s.run("Looking for updates…", func() error {
			latest, newer, err := s.backend.CheckUpdate()
			s.mu.Lock()
			s.update = uiUpdate{Checked: err == nil, Latest: latest, Newer: newer}
			if err != nil {
				s.update.Error = err.Error()
			}
			s.mu.Unlock()
			return nil
		})
		writeJSON(w, map[string]bool{"started": started})
	})
	api("POST", "update/install", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		latest, newer := s.update.Latest, s.update.Newer
		s.mu.Unlock()
		if !newer {
			http.Error(w, "there is no newer version to install", http.StatusConflict)
			return
		}
		started := s.run("Downloading version "+latest+"…", func() error {
			if err := s.backend.StartUpdate(latest); err != nil {
				return err
			}
			s.onExit()
			return nil
		})
		writeJSON(w, map[string]bool{"started": started})
	})
	api("POST", "wake-setup", func(w http.ResponseWriter, r *http.Request) {
		started := s.run("Preparing Wake-on-LAN…", func() error {
			report, err := s.backend.PrepareWake()
			s.mu.Lock()
			s.note = report
			s.mu.Unlock()
			return err
		})
		writeJSON(w, map[string]bool{"started": started})
	})
	api("POST", "rotate-token", func(w http.ResponseWriter, r *http.Request) {
		started := s.run("Creating a new pairing code…", func() error {
			if err := s.backend.RotateToken(); err != nil {
				return err
			}
			s.mu.Lock()
			s.note = "A new pairing code was created. Every phone has to scan it again."
			s.mu.Unlock()
			return nil
		})
		writeJSON(w, map[string]bool{"started": started})
	})
	api("POST", "open-log", func(w http.ResponseWriter, r *http.Request) {
		if err := s.backend.OpenLog(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	return s.guard(mux)
}

// guard lets only the window's own requests through: right Host (so a web page cannot reach it by rebinding its own
// domain to 127.0.0.1), no foreign Origin, and the secret in the address (anything else is a plain 404).
func (s *uiServer) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		want := s.host
		s.mu.Unlock()
		host, _, _ := net.SplitHostPort(r.Host)
		if (want != "" && r.Host != want) || (want == "" && host != "127.0.0.1") {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/"+s.secret+"/") {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		s.mu.Lock()
		s.lastSeen = time.Now()
		s.mu.Unlock()
		next.ServeHTTP(w, r)
	})
}
