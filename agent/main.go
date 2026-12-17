// FullControl agent: runs on a Windows PC and answers the phone app over HTTPS.
//
// First run creates, in the user's config folder (%AppData%\FullControl):
//
//	token.txt  a random secret the phone must send as "Authorization: Bearer <token>"
//	cert.pem / key.pem  a self-signed TLS certificate (the phone pins its fingerprint)
//	agent.log  what the agent did
//
// and shows the token and fingerprint so they can be entered in the app (QR pairing comes later).
//
// Modes: no arguments = run in the foreground as the current user; install / uninstall / status = manage the Windows
// service (administrator); service = what the service manager runs (SYSTEM, from boot); helper = what the service starts
// inside the desktop session for screen, input and locking. Built as a Windows GUI program so nothing flashes a console
// window; see cli_windows.go for how it still prints in a terminal.
package main

import (
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
)

// version is set at build time (-ldflags "-X main.version=0.5"); "dev" for local builds.
var version = "dev"

func main() {
	// Started by the Windows service manager: run as the service.
	if isService, _ := svc.IsWindowsService(); isService {
		runServiceMode(os.Args[1:])
		return
	}
	attachConsole()
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "helper" { // the service starts this inside the desktop session
		runHelper(args[1:])
		return
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		os.Exit(runCommand(args[0], args[1:]))
	}
	runAgent(args)
}

// configDir is where the token, certificate and log live: %AppData%\FullControl unless overridden.
func configDir(override string) (string, error) {
	dir := override
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "FullControl")
	}
	return dir, os.MkdirAll(dir, 0o700)
}

func runAgent(args []string) {
	flags := flag.NewFlagSet("fullcontrol-agent", flag.ExitOnError)
	port := flags.Int("port", defaultPort, "port to listen on")
	override := flags.String("config", "", "config folder (default: user config dir/FullControl)")
	pairingPNG := flags.String("pairing-png", "", "also write the pairing QR code to this PNG file (used by tests)")
	dryRun := flags.Bool("dry-run", false, "pretend: log power actions, commands and input instead of doing them, and serve a test-pattern screen")
	flags.Parse(args)

	dir, err := configDir(*override)
	if err != nil {
		fatal(err)
	}
	setupLogging(dir)

	// Started by double-clicking (or from the Start menu): open the app window instead of a program that stops when closed.
	if !hasConsole && len(args) == 0 {
		os.Exit(runGUI())
	}

	token, err := loadOrCreateToken(filepath.Join(dir, "token.txt"))
	if err != nil {
		fatal(err)
	}
	cert, fingerprint, err := loadOrCreateCert(dir)
	if err != nil {
		fatal(err)
	}

	svc := services{pw: osPower{}, sh: osShell{}, scr: osScreen{}, in: osInput{}, clip: osClipboard{}}
	if *dryRun {
		svc = services{pw: dryRunPower{}, sh: dryRunShell{}, scr: dryRunScreen{}, in: dryRunInput{}, clip: &dryRunClipboard{}}
		log.Print("dry run: power actions, commands and mouse/keyboard input are only logged, and the screen is a test pattern")
	}

	srv := &http.Server{
		Handler:   newHandler(token, svc, powerDelay),
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
	}
	hardenServer(srv)
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		fatal(fmt.Errorf("cannot listen on port %d (is the agent already running?): %w", *port, err))
	}
	if *pairingPNG != "" {
		if m, err := qrMatrix(pairingCode(pairingHosts(), *port, token, fingerprint)); err == nil {
			if data, err := qrPNG(m, 6); err == nil {
				os.WriteFile(*pairingPNG, data, 0o600)
			}
		}
	}
	fmt.Fprintf(consoleOut, "FullControl agent %s\nListening on port %d\nToken: %s\nCertificate SHA-256: %s\n", version, *port, token, fingerprint)
	log.Printf("FullControl agent %s listening on port %d", version, *port)
	if !hasConsole && len(args) == 0 {
		// Started by hand with no terminal: show how to pair, since there is nowhere to print it.
		go showPairing("FullControl agent "+version+" is running (until you close it or sign out; it was not installed).", token, fingerprint, *port)
	}
	fatal(srv.ServeTLS(limitListener(ln, maxConnections, maxPerPeer), "", ""))
}

// fatal logs the error, tells the user if there is no terminal to show it in, and exits.
func fatal(err error) {
	log.Print(err)
	if !hasConsole {
		report("FullControl agent", err.Error(), true)
	}
	os.Exit(1)
}

// setupLogging writes the log to agent.log (and to the terminal if there is one). The file never grows past 1 MB (the older half
// is kept as agent.log.1), however long the program runs.
func setupLogging(dir string) {
	f, err := openLogFile(filepath.Join(dir, "agent.log"), 1<<20)
	switch {
	case err != nil:
		log.SetOutput(consoleOut)
	case hasConsole:
		log.SetOutput(io.MultiWriter(f, consoleOut))
	default:
		log.SetOutput(f)
	}
}

const defaultPort = 8443

// powerDelay is how long the agent waits after answering a power request before acting, so the reply gets out first.
const powerDelay = 700 * time.Millisecond

// newHandler builds everything the agent serves. Every route needs the token.
func newHandler(token string, svc services, delay time.Duration) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/speedtest", speedTestHandler())
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/info", func(w http.ResponseWriter, r *http.Request) {
		host, _ := os.Hostname()
		capabilities := svc.capabilities()
		writeJSON(w, map[string]any{
			"name":          host,
			"os":            runtime.GOOS,
			"arch":          runtime.GOARCH,
			"agentVersion":  version,
			"uptimeSeconds": uptimeSeconds(),
			"capabilities":  capabilities,
			// where this PC can be reached now: the phone keeps these, so a changed address can be found again
			"addresses": localAddresses(),
			// hardware addresses, so the phone can wake this PC with a Wake-on-LAN packet while it is off
			"macs": wakeAddresses(),
		})
	})
	mux.Handle("/power/", powerHandler(svc.pw, delay))
	mux.Handle("/run", runHandler(svc.sh))
	screen, input := svc.screenRoute, svc.inputRoute
	if screen == nil {
		screen = screenHandler(svc.scr)
	}
	if input == nil {
		input = inputHandler(svc.in)
	}
	stream := svc.screenRoute // in service mode the desktop helper answers (the same proxy serves every screen path)
	if stream == nil {
		stream = streamHandler(svc.scr)
	}
	mux.Handle("/screen", screen)
	mux.Handle("/screen/stream", stream)
	ack := svc.screenRoute
	if ack == nil {
		ack = ackHandler()
	}
	mux.Handle("/screen/ack", ack)
	mux.Handle("/input", input)
	clip := svc.clipRoute
	if clip == nil {
		clip = clipboardHandler(svc.clip)
	}
	mux.Handle("/clipboard", clip)
	return requireToken(token, mux)
}

// requireToken rejects every request that lacks the right bearer token.
func requireToken(token string, next http.Handler) http.Handler {
	want := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), want) != 1 {
			time.Sleep(300 * time.Millisecond)    // slows down guessing
			w.Header().Set("Connection", "close") // a peer without the token does not get to keep its connection
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
