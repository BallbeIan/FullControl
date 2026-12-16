package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

// The FullControl window: what you get when you open the program from the Start menu or by double-clicking it. It shows
// the page in uiassets/ (see gui.go) in a Microsoft Edge WebView2 view, which Windows 10 and 11 include. Where that is
// missing, the same page opens in an Edge application window instead (no address bar or tabs), and as a last resort the
// person is told how to get it.

type winBackend struct{}

func servicePort() int {
	if manager, err := mgr.Connect(); err == nil {
		defer manager.Disconnect()
		if s, err := manager.OpenService(serviceName); err == nil {
			defer s.Close()
			if cfg, err := s.Config(); err == nil {
				if port, ok := portOf(cfg.BinaryPathName); ok {
					return port
				}
			}
		}
	}
	return defaultPort
}

func (winBackend) Facts() uiFacts {
	installed, state := serviceState()
	name, _ := os.Hostname()
	return uiFacts{
		Version: version, Installed: installed, Running: installed && stateText(state) == "running",
		StateText: stateText(state), Port: servicePort(), Hostname: name, Hosts: pairingHosts(),
	}
}

func (winBackend) Pairing() ([]byte, []string, error) {
	if installed, _ := serviceState(); !installed {
		return nil, nil, errors.New("this PC is not set up yet")
	}
	dir := serviceConfigDir()
	token, err := loadOrCreateToken(filepath.Join(dir, "token.txt"))
	if err != nil {
		return nil, nil, err
	}
	_, fingerprint, err := loadOrCreateCert(dir)
	if err != nil {
		return nil, nil, err
	}
	hosts := pairingHosts()
	matrix, err := qrMatrix(pairingCode(hosts, servicePort(), token, fingerprint))
	if err != nil {
		return nil, nil, err
	}
	png, err := qrPNG(matrix, 8)
	return png, hosts, err
}

func (winBackend) Install() error { return install(0) }

func (winBackend) Uninstall() error {
	// A copy installed with the Setup program is removed by that program's own uninstaller (it also deletes the program
	// files); a loose copy only has the service and settings to remove.
	if uninstaller := filepath.Join(installDir(), "unins000.exe"); fileExists(uninstaller) {
		cmd := exec.Command(uninstaller, "/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200}
		if err := cmd.Start(); err != nil {
			return err
		}
		return cmd.Process.Release()
	}
	return uninstall(true)
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

func (winBackend) CheckUpdate() (string, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return checkForUpdate(ctx)
}

func (winBackend) StartUpdate(latest string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return startUpdate(ctx, latest, true)
}

func (winBackend) RotateToken() error { return rotateToken() }

func (winBackend) PrepareWake() (string, error) { return prepareWake() }

func (winBackend) OpenLog() error {
	path := filepath.Join(serviceConfigDir(), "agent.log")
	if !fileExists(path) {
		return errors.New("there is no log yet")
	}
	return exec.Command(windowsTool("explorer.exe"), "/select,"+path).Start()
}

// runGUI opens the app window and returns when it is closed (the process exit code).
func runGUI() int {
	// The service's token and settings are only readable by administrators, so the window runs as one (one Windows prompt).
	if !isAdmin() {
		if err := relaunchElevated("gui"); err != nil {
			return 1
		}
		return 0
	}
	quiet = true
	runtime.LockOSThread()

	// One window at a time: a second launch just ends.
	if h, err := windows.CreateMutex(nil, false, utf16Ptr(`Global\FullControlAppWindow`)); err != nil || windows.GetLastError() == windows.ERROR_ALREADY_EXISTS {
		_ = h
		return 0
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		report("FullControl", "Could not start the window: "+err.Error(), true)
		return 1
	}
	exit := make(chan struct{}, 1)
	var view webview2.WebView
	srv := newUIServer(winBackend{}, func() {
		select {
		case exit <- struct{}{}:
		default:
		}
		if view != nil {
			view.Dispatch(view.Terminate)
		}
	})
	srv.setHost(ln.Addr().String())
	go http.Serve(ln, srv.handler())
	url := fmt.Sprintf("http://%s/%s/", ln.Addr().String(), srv.secret)
	if file := testHook("FULLCONTROL_GUI_URLFILE"); file != "" { // lets the CI test find the page of the window it opened
		os.WriteFile(file, []byte(url), 0o600)
	}

	// The window's browser profile goes in the user's own local app data. (Not in the locked ProgramData folder: Edge's sandboxed
	// helper processes cannot write there, which made the window fail to start. The address it holds has a secret that is new on
	// every start, so a leftover history entry is worthless.)
	dataDir := filepath.Join(knownFolder(windows.FOLDERID_LocalAppData, os.TempDir()), "FullControl")
	os.MkdirAll(dataDir, 0o700)
	view = webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      filepath.Join(dataDir, "webview"),
		AutoFocus:     true,
		WindowOptions: webview2.WindowOptions{Title: "FullControl", Width: 520, Height: 720, IconId: 1, Center: true},
	})
	if view != nil {
		defer view.Destroy()
		view.SetSize(520, 720, webview2.HintNone)
		view.Navigate(url)
		view.Run()
		return 0
	}

	// No WebView2: use an Edge application window.
	if edge := findEdge(); edge != "" {
		profile := filepath.Join(dataDir, "edge")
		cmd := exec.Command(edge, "--app="+url, "--window-size=520,720", "--user-data-dir="+profile, "--no-first-run")
		if err := cmd.Start(); err == nil {
			for {
				select {
				case <-exit:
					return 0
				case <-time.After(2 * time.Second):
					if srv.idleFor() > 20*time.Second { // the page polls every 1.5 s, so this means its window is gone
						return 0
					}
				}
			}
		}
	}
	report("FullControl", "FullControl needs Microsoft Edge WebView2, which comes with Windows 10 and 11 but seems to be missing here.\n\n"+
		"Get it from https://developer.microsoft.com/microsoft-edge/webview2 (Evergreen runtime) and open FullControl again.", true)
	return 1
}

func findEdge() string {
	for _, base := range []string{knownFolder(windows.FOLDERID_ProgramFilesX86, ""), knownFolder(windows.FOLDERID_ProgramFiles, "")} {
		p := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
		if base != "" && strings.HasSuffix(p, "msedge.exe") && fileExists(p) {
			return p
		}
	}
	return ""
}
