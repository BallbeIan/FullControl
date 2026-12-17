package main

import (
	"image"
	"net/http"
	"time"
)

// Everything the agent can do to the PC sits behind a small interface, so the real Windows code, the dry-run
// pretend code and the test fakes are interchangeable.

type shellResult struct {
	Output    string `json:"output"`
	ExitCode  int    `json:"exitCode"`
	TimedOut  bool   `json:"timedOut"`
	Truncated bool   `json:"truncated"`
}

type shell interface {
	Supported() bool
	Run(command, shellName string, timeout time.Duration) shellResult // shellName: "cmd" or "powershell"
}

type screenSource interface {
	Supported() bool
	// Capture returns the whole primary screen, scaled down to at most width pixels wide (never scaled up), with its
	// origin at (0,0). Doing the scaling here lets a source do it cheaply, without ever holding a 4K picture in Go.
	Capture(width int) (*image.RGBA, error)
}

// inputEvent is one thing the phone does to the PC: click, move, scroll, type text or press a key.
// X and Y are fractions (0 to 1) of the screen, so they don't depend on resolution.
type inputEvent struct {
	Type      string   `json:"type"`
	X         float64  `json:"x"`
	Y         float64  `json:"y"`
	Button    string   `json:"button"`
	Double    bool     `json:"double"`
	DY        int      `json:"dy"` // scroll: positive scrolls down
	Text      string   `json:"text"`
	Key       string   `json:"key"`
	Modifiers []string `json:"modifiers"`
}

type inputSink interface {
	Supported() bool
	Do(e inputEvent) error
}

type services struct {
	pw   power
	sh   shell
	scr  screenSource
	in   inputSink
	clip clipboardSource // nil where there is no clipboard (tests)

	// In service mode, screen and input are answered by the desktop helper, so these routes replace the built-in
	// handlers (nil means use the built-in ones).
	screenRoute, inputRoute, clipRoute http.Handler
}

// capabilities is what /info tells the phone this agent can do. "screen" covers seeing the screen and driving it.
func (s services) capabilities() []string {
	caps := []string{}
	if s.pw.Supported() {
		caps = append(caps, "power")
	}
	if s.sh.Supported() {
		caps = append(caps, "commands", "powershell") // "powershell": /run accepts {"shell":"powershell"} (agent 1.26 and newer)
	}
	if s.scr.Supported() && s.in.Supported() {
		caps = append(caps, "screen")
	}
	if s.clip != nil && s.clip.Supported() || s.clipRoute != nil {
		caps = append(caps, "clipboard") // GET/POST /clipboard (agent 1.28 and newer)
	}
	return caps
}
