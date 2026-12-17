package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

const (
	maxOutput      = 256 << 10 // bytes of command output kept
	defaultTimeout = 30 * time.Second
	maxTimeout     = 300 * time.Second
)

// limitedBuffer keeps the first maxOutput bytes and drops the rest.
type limitedBuffer struct {
	buf       bytes.Buffer
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	room := maxOutput - l.buf.Len()
	if room <= 0 {
		l.truncated = true
		return len(p), nil
	}
	if len(p) > room {
		l.buf.Write(p[:room])
		l.truncated = true
		return len(p), nil
	}
	l.buf.Write(p)
	return len(p), nil
}

// runCmd runs a prepared command to completion, capturing stdout and stderr together. The caller's context decides
// when it times out.
// commandStarted, if set, is called with a command that has just started. It returns what ends everything the command started
// (used when it runs out of time) and what frees the resources it took. Set by shell_windows.go.
var commandStarted func(cmd *exec.Cmd) (terminate, release func())

// runSlots limits how many commands run at once: each is a process on the PC, started by anyone holding the token.
var runSlots = make(chan struct{}, 4)

func runCmd(ctx context.Context, cmd *exec.Cmd) shellResult {
	var out limitedBuffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	cmd.WaitDelay = 2 * time.Second // don't hang on grandchildren that keep the pipe open
	err := cmd.Start()
	var terminate, release func()
	if err == nil {
		if commandStarted != nil {
			terminate, release = commandStarted(cmd)
		}
		err = cmd.Wait()
	}
	if release != nil {
		defer release()
	}
	if terminate != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		terminate() // out of time: everything the command started goes too, not just cmd.exe itself
	}
	res := shellResult{Output: strings.ToValidUTF8(out.buf.String(), "?"), Truncated: out.truncated}
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		res.TimedOut = true
		res.ExitCode = -1
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitCode()
	case err != nil:
		res.ExitCode = -1
		res.Output += err.Error()
	}
	return res
}

type runRequest struct {
	Command        string `json:"command"`
	Shell          string `json:"shell"` // "cmd" (also when left out, as older apps do) or "powershell"
	TimeoutSeconds int    `json:"timeoutSeconds"`
}

// runHandler serves POST /run {"command": "...", "timeoutSeconds": 30} and answers with the output and exit code.
func runHandler(sh shell) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		if !sh.Supported() {
			http.Error(w, "commands are not supported on this PC", http.StatusNotImplemented)
			return
		}
		var req runRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Command) == "" {
			http.Error(w, "send JSON like {\"command\": \"hostname\"}", http.StatusBadRequest)
			return
		}
		switch req.Shell {
		case "":
			req.Shell = "cmd"
		case "cmd", "powershell":
		default:
			http.Error(w, "shell must be cmd or powershell", http.StatusBadRequest)
			return
		}
		timeout := defaultTimeout
		if req.TimeoutSeconds > 0 {
			timeout = time.Duration(req.TimeoutSeconds) * time.Second
		}
		if timeout > maxTimeout {
			timeout = maxTimeout
		}
		select {
		case runSlots <- struct{}{}:
			defer func() { <-runSlots }()
		default:
			http.Error(w, "too many commands are running at once, try again in a moment", http.StatusTooManyRequests)
			return
		}
		// Only what kind of command it was is logged, never all of it: commands often hold passwords (net use ... /user:x password).
		first, _, _ := strings.Cut(strings.TrimSpace(req.Command), " ")
		if r := []rune(first); len(r) > 40 {
			first = string(r[:40]) + "…"
		}
		log.Printf("run (%s): %q (%d characters)", req.Shell, first, len([]rune(req.Command)))
		writeJSON(w, sh.Run(req.Command, req.Shell, timeout))
	})
}

// dryRunShell pretends to run commands.
type dryRunShell struct{}

func (dryRunShell) Supported() bool { return true }
func (dryRunShell) Run(command, shellName string, _ time.Duration) shellResult {
	return shellResult{Output: "[dry run] not run (" + shellName + "): " + command}
}
