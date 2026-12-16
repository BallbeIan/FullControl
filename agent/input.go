package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"
)

// Two taps on a phone never land on exactly the same spot, and on a big screen that is dozens of pixels, while Windows only counts a
// double click when the two clicks are within a few pixels of each other. So a click that follows another soon and close by is
// placed exactly where the first one was.
const (
	snapWithin = 700 * time.Millisecond
	snapX      = 0.03 // as a fraction of the screen width
	snapY      = 0.05
)

type clickSnapper struct {
	mu   sync.Mutex
	at   time.Time
	x, y float64
}

func (s *clickSnapper) snap(x, y float64, now time.Time) (float64, float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.at.IsZero() && now.Sub(s.at) < snapWithin && math.Abs(x-s.x) < snapX && math.Abs(y-s.y) < snapY {
		s.at = now
		return s.x, s.y
	}
	s.at, s.x, s.y = now, x, y
	return x, y
}

var keyNames = map[string]bool{
	"enter": true, "esc": true, "backspace": true, "tab": true, "delete": true, "space": true,
	"up": true, "down": true, "left": true, "right": true, "home": true, "end": true,
	"pageup": true, "pagedown": true, "win": true,
	"f1": true, "f2": true, "f3": true, "f4": true, "f5": true, "f6": true,
	"f7": true, "f8": true, "f9": true, "f10": true, "f11": true, "f12": true,
}

var modifierNames = map[string]bool{"ctrl": true, "alt": true, "shift": true, "win": true}

// validate checks an input event before anything is done with it.
func (e inputEvent) validate() error {
	inScreen := func() error {
		if e.X < 0 || e.X > 1 || e.Y < 0 || e.Y > 1 {
			return errors.New("x and y must be between 0 and 1")
		}
		return nil
	}
	switch e.Type {
	case "move":
		return inScreen()
	case "click", "down", "up":
		if err := inScreen(); err != nil {
			return err
		}
		switch e.Button {
		case "", "left", "right", "middle":
		default:
			return errors.New("button must be left, right or middle")
		}
	case "scroll":
		if e.DY == 0 || e.DY < -50 || e.DY > 50 {
			return errors.New("dy must be between -50 and 50, and not 0")
		}
	case "text":
		if e.Text == "" || utf8.RuneCountInString(e.Text) > 2000 {
			return errors.New("text must be 1 to 2000 characters")
		}
	case "key":
		if !keyNames[e.Key] && utf8.RuneCountInString(e.Key) != 1 {
			return fmt.Errorf("unknown key %q", e.Key)
		}
		for _, m := range e.Modifiers {
			if !modifierNames[m] {
				return fmt.Errorf("unknown modifier %q", m)
			}
		}
	default:
		return fmt.Errorf("unknown input type %q", e.Type)
	}
	return nil
}

// inputHandler serves POST /input with one inputEvent as JSON.
func inputHandler(in inputSink) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		if !in.Supported() {
			http.Error(w, "input is not supported on this PC", http.StatusNotImplemented)
			return
		}
		var e inputEvent
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&e); err != nil {
			http.Error(w, "send JSON like {\"type\":\"click\",\"x\":0.5,\"y\":0.5}", http.StatusBadRequest)
			return
		}
		if err := e.validate(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := in.Do(e); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
}

// dryRunInput only logs what it would have done.
type dryRunInput struct{}

func (dryRunInput) Supported() bool { return true }
func (dryRunInput) Do(e inputEvent) error {
	switch e.Type {
	case "click":
		log.Printf("input: click %s at %.2f,%.2f double=%v (dry run)", e.Button, e.X, e.Y, e.Double)
	case "text":
		log.Printf("input: type %d characters (dry run)", utf8.RuneCountInString(e.Text))
	default:
		log.Printf("input: %s (dry run)", e.Type)
	}
	return nil
}
