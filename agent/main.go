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
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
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

	// Started by double-clicking: offer the proper setup instead of a program that stops when the window closes.
	if !hasConsole && len(args) == 0 {
		if installed, _ := serviceState(); installed {
			if askYesNo("FullControl agent", "The FullControl agent is already installed and starts with Windows.\n\nShow the QR code for pairing a phone? (Windows will ask for administrator permission.)") {
				if err := relaunchElevated("status"); err != nil {
					fatal(err)
				}
			}
			return
		}
		if askYesNo("FullControl agent", "Install the FullControl agent so it starts with Windows, even before anyone signs in?\n\nWindows will ask for your permission (administrator) to set this up.\n\nChoose No to just run it once without installing.") {
			if err := relaunchElevated("install"); err != nil {
				fatal(err)
			}
			return
		}
	}

	token, err := loadOrCreateToken(filepath.Join(dir, "token.txt"))
	if err != nil {
		fatal(err)
	}
	cert, fingerprint, err := loadOrCreateCert(dir)
	if err != nil {
		fatal(err)
	}

	svc := services{pw: osPower{}, sh: osShell{}, scr: osScreen{}, in: osInput{}}
	if *dryRun {
		svc = services{pw: dryRunPower{}, sh: dryRunShell{}, scr: dryRunScreen{}, in: dryRunInput{}}
		log.Print("dry run: power actions, commands and mouse/keyboard input are only logged, and the screen is a test pattern")
	}

	srv := &http.Server{
		Handler:           newHandler(token, svc, powerDelay),
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
		ReadHeaderTimeout: 10 * time.Second,
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		fatal(fmt.Errorf("cannot listen on port %d (is the agent already running?): %w", *port, err))
	}
	if *pairingPNG != "" {
		if m, err := qrMatrix(pairingCode(localAddresses(), *port, token, fingerprint)); err == nil {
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
	fatal(srv.ServeTLS(ln, "", ""))
}

// fatal logs the error, tells the user if there is no terminal to show it in, and exits.
func fatal(err error) {
	log.Print(err)
	if !hasConsole {
		report("FullControl agent", err.Error(), true)
	}
	os.Exit(1)
}

// setupLogging writes the log to agent.log (and to the terminal if there is one). The log is restarted when it grows
// past 1 MB.
func setupLogging(dir string) {
	path := filepath.Join(dir, "agent.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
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
	return requireToken(token, mux)
}

// requireToken rejects every request that lacks the right bearer token.
func requireToken(token string, next http.Handler) http.Handler {
	want := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), want) != 1 {
			time.Sleep(300 * time.Millisecond) // slows down guessing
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

func loadOrCreateToken(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		if t := strings.TrimSpace(string(b)); len(t) >= 32 {
			return t, nil
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	t := hex.EncodeToString(raw)
	return t, os.WriteFile(path, []byte(t+"\n"), 0o600)
}

func loadOrCreateCert(dir string) (tls.Certificate, string, error) {
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if cert, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
		return cert, fingerprintOf(cert.Certificate[0]), nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	host, _ := os.Hostname()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "FullControl agent on " + host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, fingerprintOf(der), nil
}

func fingerprintOf(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}
