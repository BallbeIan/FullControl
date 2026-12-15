// FullControl agent: runs on a Windows PC and answers the phone app over HTTPS.
//
// First run creates, in the user's config folder (%AppData%\FullControl on Windows):
//
//	token.txt  a random secret the phone must send as "Authorization: Bearer <token>"
//	cert.pem / key.pem  a self-signed TLS certificate (the phone pins its fingerprint)
//
// and prints the token and fingerprint so they can be entered in the app (QR pairing comes later).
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
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// version is set at build time (-ldflags "-X main.version=0.5"); "dev" for local builds.
var version = "dev"

func main() {
	port := flag.Int("port", 8443, "port to listen on")
	dir := flag.String("config", "", "config folder (default: user config dir/FullControl)")
	dryRun := flag.Bool("dry-run", false, "pretend: log power actions, commands and input instead of doing them, and serve a test-pattern screen")
	flag.Parse()

	if *dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		*dir = filepath.Join(base, "FullControl")
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		log.Fatal(err)
	}

	token, err := loadOrCreateToken(filepath.Join(*dir, "token.txt"))
	if err != nil {
		log.Fatal(err)
	}
	cert, fingerprint, err := loadOrCreateCert(*dir)
	if err != nil {
		log.Fatal(err)
	}

	svc := services{pw: osPower{}, sh: osShell{}, scr: osScreen{}, in: osInput{}}
	if *dryRun {
		svc = services{pw: dryRunPower{}, sh: dryRunShell{}, scr: dryRunScreen{}, in: dryRunInput{}}
		log.Print("dry run: power actions, commands and mouse/keyboard input are only logged, and the screen is a test pattern")
	}

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", *port),
		Handler:           newHandler(token, svc, powerDelay),
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
		ReadHeaderTimeout: 10 * time.Second,
	}
	fmt.Printf("FullControl agent %s\nListening on port %d\nToken: %s\nCertificate SHA-256: %s\n", version, *port, token, fingerprint)
	log.Fatal(srv.ListenAndServeTLS("", ""))
}

// powerDelay is how long the agent waits after answering a power request before acting, so the reply gets out first.
const powerDelay = 700 * time.Millisecond

// newHandler builds everything the agent serves. Every route needs the token.
func newHandler(token string, svc services, delay time.Duration) http.Handler {
	mux := http.NewServeMux()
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
	mux.Handle("/screen", screenHandler(svc.scr))
	mux.Handle("/input", inputHandler(svc.in))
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
