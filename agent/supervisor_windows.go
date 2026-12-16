package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"log"
	"math/big"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const noSession = 0xFFFFFFFF

func currentSessionID() uint32 {
	var id uint32
	windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &id)
	return id
}

// supervisor keeps one helper process running in whichever session is on the console, and restarts it when someone
// signs in or out, switches user, or the helper dies. Every two seconds it checks.
type supervisor struct {
	exe        string
	secretPath string
	secret     string

	mu      sync.Mutex
	process windows.Handle
	session uint32
	port    int
}

func newSupervisor(exe, dir string) (*supervisor, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	s := &supervisor{exe: exe, secretPath: filepath.Join(dir, helperSecretFile), secret: hex.EncodeToString(raw)}
	return s, os.WriteFile(s.secretPath, []byte(s.secret), 0o600)
}

func (s *supervisor) run(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		s.tick()
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.killLocked()
			s.mu.Unlock()
			return
		case <-t.C:
		}
	}
}

func (s *supervisor) aliveLocked() bool {
	if s.process == 0 {
		return false
	}
	ev, err := windows.WaitForSingleObject(s.process, 0)
	return err == nil && ev == uint32(windows.WAIT_TIMEOUT)
}

func (s *supervisor) killLocked() {
	if s.process != 0 {
		windows.TerminateProcess(s.process, 0)
		windows.CloseHandle(s.process)
		s.process, s.port = 0, 0
	}
}

func (s *supervisor) tick() {
	session := windows.WTSGetActiveConsoleSessionId()
	s.mu.Lock()
	defer s.mu.Unlock()
	if session == noSession { // e.g. between sessions
		s.killLocked()
		return
	}
	if s.aliveLocked() && s.session == session {
		return
	}
	s.killLocked()
	n, _ := rand.Int(rand.Reader, big.NewInt(16000))
	port := 49152 + int(n.Int64())
	proc, err := launchInSession(session, s.exe, fmt.Sprintf(`"%s" helper -port %d`, s.exe, port))
	if err != nil {
		log.Printf("supervisor: could not start the helper in session %d: %v", session, err)
		return
	}
	s.process, s.session, s.port = proc, session, port
	log.Printf("supervisor: helper started in session %d on port %d", session, port)
}

// available reports the helper's port, if one is running.
func (s *supervisor) available() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.aliveLocked() && s.port != 0 {
		return s.port, true
	}
	return 0, false
}

// launchInSession starts a program as SYSTEM inside another session, which is how the helper gets a desktop to work
// with: it copies the service's own token and moves the copy to the target session.
func launchInSession(session uint32, exe, cmdline string) (windows.Handle, error) {
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &self); err != nil {
		return 0, fmt.Errorf("OpenProcessToken: %w", err)
	}
	defer self.Close()
	var primary windows.Token
	if err := windows.DuplicateTokenEx(self, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary); err != nil {
		return 0, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	defer primary.Close()
	if err := windows.SetTokenInformation(primary, windows.TokenSessionId, (*byte)(unsafe.Pointer(&session)), 4); err != nil {
		return 0, fmt.Errorf("SetTokenInformation(session): %w", err)
	}
	// The helper only needs to see the screen, send input and lock the PC, none of which takes a special privilege. It gets SYSTEM's
	// identity without SYSTEM's privileges (no debugging other programs, loading drivers, impersonating users...), so a flaw in it
	// is worth much less to an attacker.
	restricted, err := restrictedCopy(primary)
	if err != nil {
		return 0, fmt.Errorf("CreateRestrictedToken: %w", err)
	}
	defer restricted.Close()
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	line, err := windows.UTF16PtrFromString(cmdline)
	if err != nil {
		return 0, err
	}
	si := windows.StartupInfo{Desktop: desktop}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcessAsUser(restricted, nil, line, nil, nil, false, windows.CREATE_NO_WINDOW|windows.CREATE_UNICODE_ENVIRONMENT, nil, nil, &si, &pi); err != nil {
		return 0, fmt.Errorf("CreateProcessAsUser: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

var errNoDesktop = errors.New("this PC has no desktop session right now, so there is nothing to show or control")

// proxy forwards a request to the helper (adding its secret), or answers 503 if there is no helper.
func (s *supervisor) proxy() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		port, ok := s.available()
		if !ok {
			http.Error(w, errNoDesktop.Error(), http.StatusServiceUnavailable)
			return
		}
		(&httputil.ReverseProxy{
			Director: func(req *http.Request) {
				req.URL.Scheme = "http"
				req.URL.Host = fmt.Sprintf("127.0.0.1:%d", port)
				req.Header.Del("Authorization") // the phone's token stays here; the helper has its own secret
				req.Header.Set(helperHeader, s.secret)
			},
			FlushInterval: -1,
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				http.Error(w, "the desktop helper did not answer: "+err.Error(), http.StatusServiceUnavailable)
			},
		}).ServeHTTP(w, r)
	})
}

// servicePower does power actions as SYSTEM, except locking, which has to happen inside the desktop session.
type servicePower struct {
	sup   *supervisor
	local osPower
}

func (servicePower) Supported() bool { return true }

func (p servicePower) Do(action string) error {
	if action != "lock" {
		return p.local.Do(action)
	}
	port, ok := p.sup.available()
	if !ok {
		return errNoDesktop
	}
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/lock", port), nil)
	req.Header.Set(helperHeader, p.sup.secret)
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the desktop helper refused to lock: %s", resp.Status)
	}
	return nil
}

// helperPresence stands in for the screen and input in service mode. The real work happens in the helper; this only
// tells /info that the PC supports it (the helper may take a moment to appear after boot, or sign-in).
type helperPresence struct{}

func (helperPresence) Supported() bool                  { return true }
func (helperPresence) Capture(int) (*image.RGBA, error) { return nil, errNoDesktop }
func (helperPresence) Do(e inputEvent) error            { return errNoDesktop }

var procCreateRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")

// restrictedCopy is a copy of the token with every privilege removed except the one every process has (SeChangeNotify).
func restrictedCopy(t windows.Token) (windows.Token, error) {
	const disableMaxPrivilege = 0x1
	var out windows.Token
	r, _, err := procCreateRestrictedToken.Call(uintptr(t), disableMaxPrivilege, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return 0, err
	}
	return out, nil
}
