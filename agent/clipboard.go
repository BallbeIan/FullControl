package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"
)

// The clipboard is text only, in both directions: the phone can read what is copied on the PC and put text on the PC's clipboard.
// What is on the clipboard is private (it is often a password), so it is never written to the log, only its length.

// maxClipboard is the most text one request carries (1 MB). More than that is refused when sending and cut when reading.
const maxClipboard = 1 << 20

type clipboardSource interface {
	Supported() bool
	Get() (string, error) // "" when the clipboard holds no text
	Set(text string) error
}

type clipboardBody struct {
	Text string `json:"text"`
}

func clipboardHandler(c clipboardSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c == nil || !c.Supported() {
			http.Error(w, "the clipboard is not supported on this PC", http.StatusNotImplemented)
			return
		}
		switch r.Method {
		case http.MethodGet:
			text, err := c.Get()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			truncated := false
			if len(text) > maxClipboard {
				text, truncated = cutAtRune(text, maxClipboard), true
			}
			log.Printf("clipboard: read %d characters", utf8.RuneCountInString(text))
			writeJSON(w, map[string]any{"text": text, "truncated": truncated})
		case http.MethodPost:
			var body clipboardBody
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 3*maxClipboard)) // JSON escaping can make text longer
			if err := dec.Decode(&body); err != nil {
				http.Error(w, "send JSON like {\"text\":\"hello\"}", http.StatusBadRequest)
				return
			}
			if len(body.Text) > maxClipboard {
				http.Error(w, "that text is longer than 1 MB", http.StatusRequestEntityTooLarge)
				return
			}
			if err := c.Set(body.Text); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			n := utf8.RuneCountInString(body.Text)
			log.Printf("clipboard: set %d characters", n)
			writeJSON(w, map[string]any{"ok": true, "characters": n})
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "use GET or POST", http.StatusMethodNotAllowed)
		}
	})
}

// cutAtRune shortens s to at most n bytes without splitting a character.
func cutAtRune(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// windowsNewlines and phoneNewlines convert between the two line ending styles.
func windowsNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}
func phoneNewlines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// dryRunClipboard keeps the text in memory (so tests and -dry-run can check the round trip without touching the real clipboard).
type dryRunClipboard struct {
	mu   sync.Mutex
	text string
}

func (*dryRunClipboard) Supported() bool { return true }
func (c *dryRunClipboard) Get() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, nil
}
func (c *dryRunClipboard) Set(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text = text
	return nil
}
