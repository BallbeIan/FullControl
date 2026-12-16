package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	firewallName = "FullControlAgent"
	exeName      = "fullcontrol-agent.exe"
)

// Where the phone may connect from: this network, and Tailscale (IPv4 and IPv6 ranges). Nothing else on the internet.
const firewallSources = "LocalSubnet,100.64.0.0/10,fd7a:115c:a1e0::/48"

func installDir() string {
	return filepath.Join(knownFolder(windows.FOLDERID_ProgramFiles, `C:\Program Files`), "FullControl")
}

// output runs a program without a window and returns what it printed.
func output(name string, args ...string) (string, error) {
	cmd := exec.Command(systemTool(name), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// serviceState says whether the service is installed and what it is doing. It asks for the least permission
// possible, so it works for ordinary users too.
func serviceState() (installed bool, state svc.State) {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, 0
	}
	defer windows.CloseServiceHandle(manager)
	name, _ := windows.UTF16PtrFromString(serviceName)
	service, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false, 0
	}
	defer windows.CloseServiceHandle(service)
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(service, &st); err != nil {
		return true, 0
	}
	return true, svc.State(st.CurrentState)
}

func stateText(state svc.State) string {
	switch state {
	case svc.Running:
		return "running"
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "starting"
	case svc.StopPending:
		return "stopping"
	}
	return "in an unknown state"
}

// needAdmin makes sure we have administrator rights. With a terminal it says so; without one (double-clicked) it asks
// Windows for them and starts this command again elevated, in which case the caller should stop.
func needAdmin(args ...string) (proceed bool, err error) {
	if isAdmin() {
		return true, nil
	}
	if hasConsole {
		return false, errors.New("run this in a terminal opened with \"Run as administrator\", or double-click the .exe")
	}
	return false, relaunchElevated(args...)
}

var portPattern = regexp.MustCompile(`-port (\d+)`)

// portOf reads the port out of the service's command line.
func portOf(commandLine string) (int, bool) {
	if m := portPattern.FindStringSubmatch(commandLine); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n, true
		}
	}
	return 0, false
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	// The old copy may still be shutting down: try for a few seconds.
	var last error
	for i := 0; i < 10; i++ {
		if last = os.WriteFile(to, data, 0o755); last == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return last
}

func samePath(a, b string) bool {
	ai, err1 := os.Stat(a)
	bi, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ai, bi)
}

// stopAndWait stops the service and waits (up to 20 seconds) until it has really stopped.
func stopAndWait(s *mgr.Service) {
	st, err := s.Query()
	if err != nil || st.State == svc.Stopped {
		return
	}
	s.Control(svc.Stop)
	for i := 0; i < 40; i++ {
		if st, err = s.Query(); err != nil || st.State == svc.Stopped {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// killStrays ends leftover agent or helper processes (but never this one), so files can be replaced.
func killStrays() {
	output("taskkill", "/f", "/fi", fmt.Sprintf("PID ne %d", os.Getpid()), "/im", exeName)
}

// lockDown limits a folder to SYSTEM and administrators (by their well-known IDs, so it works in any language). Files
// inside inherit this by themselves; touching them one by one (icacls /T) broke access to existing ones.
func lockDown(dir string) error {
	out, err := output("icacls", dir, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F")
	if err != nil {
		return fmt.Errorf("could not restrict %s: %s", dir, out)
	}
	return nil
}

// install copies the agent to Program Files, restricts its settings folder, opens the firewall for the phone's
// networks, registers the Windows service (starts at boot, restarts itself if it fails) and starts it.
func install(port int) error {
	if ok, err := needAdmin(installArgs(port)...); !ok {
		return err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()

	existing, _ := manager.OpenService(serviceName)
	if existing != nil {
		defer existing.Close()
		if port == 0 {
			if cfg, err := existing.Config(); err == nil {
				port, _ = portOf(cfg.BinaryPathName)
			}
		}
		stopAndWait(existing)
	}
	if port == 0 {
		port = defaultPort
	}
	killStrays()

	self, err := os.Executable()
	if err != nil {
		return err
	}
	target := filepath.Join(installDir(), exeName)
	if err := os.MkdirAll(installDir(), 0o755); err != nil {
		return err
	}
	if !samePath(self, target) {
		if err := copyFile(self, target); err != nil {
			return fmt.Errorf("could not copy the agent to %s: %w", target, err)
		}
	}

	// The token and certificate: made now, so they can be shown straight away. The folder is locked down first so
	// they are never readable by ordinary users.
	dir := serviceConfigDir()
	if err := ensureSecureDir(dir); err != nil {
		return err
	}
	token, err := loadOrCreateToken(filepath.Join(dir, "token.txt"))
	if err != nil {
		return err
	}
	_, fingerprint, err := loadOrCreateCert(dir)
	if err != nil {
		return err
	}

	output("netsh", "advfirewall", "firewall", "delete", "rule", "name="+firewallName)
	if out, err := output("netsh", "advfirewall", "firewall", "add", "rule", "name="+firewallName, "dir=in", "action=allow",
		"protocol=TCP", "localport="+strconv.Itoa(port), "program="+target, "remoteip="+firewallSources, "profile=any", "enable=yes"); err != nil {
		return fmt.Errorf("could not add the firewall rule: %s", out)
	}

	commandLine := fmt.Sprintf(`"%s" service -port %d`, target, port)
	var service *mgr.Service
	if existing != nil {
		cfg, err := existing.Config()
		if err != nil {
			return err
		}
		cfg.BinaryPathName = commandLine
		cfg.StartType = mgr.StartAutomatic
		if err := existing.UpdateConfig(cfg); err != nil {
			return fmt.Errorf("could not update the service: %w", err)
		}
		service = existing
	} else {
		service, err = manager.CreateService(serviceName, target, mgr.Config{
			StartType:   mgr.StartAutomatic,
			DisplayName: "FullControl agent",
			Description: "Lets the FullControl phone app monitor and control this PC. Starts at boot.",
		}, "service", "-port", strconv.Itoa(port))
		if err != nil {
			return fmt.Errorf("could not create the service: %w", err)
		}
		defer service.Close()
	}
	service.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, 86400)
	service.SetRecoveryActionsOnNonCrashFailures(true)
	if err := service.Start(); err != nil && !strings.Contains(err.Error(), "already running") {
		return fmt.Errorf("installed, but the service did not start: %w", err)
	}
	output("schtasks", "/delete", "/tn", "FullControlAgent", "/f") // from an early test version that used a sign-in task

	return showPairing("Installed. The agent is a Windows service: it starts when the PC boots, even before anyone signs in, and is running now.", token, fingerprint, port)
}

func installArgs(port int) []string {
	args := []string{"install"}
	if port != 0 {
		args = append(args, "-port", strconv.Itoa(port))
	}
	return args
}

// uninstall removes the service, the firewall rule and the installed copy. The token and certificate stay unless purge
// is set, so reinstalling keeps the phone paired.
func uninstall(purge bool) error {
	args := []string{"uninstall"}
	if purge {
		args = append(args, "-purge")
	}
	if ok, err := needAdmin(args...); !ok {
		return err
	}
	if manager, err := mgr.Connect(); err == nil {
		if s, err := manager.OpenService(serviceName); err == nil {
			stopAndWait(s)
			s.Delete()
			s.Close()
		}
		manager.Disconnect()
	}
	killStrays()
	output("netsh", "advfirewall", "firewall", "delete", "rule", "name="+firewallName)
	time.Sleep(500 * time.Millisecond)
	os.Remove(filepath.Join(installDir(), exeName)) // fails harmlessly if this is the copy that is running
	os.Remove(installDir())
	if purge {
		if fi, err := os.Lstat(serviceConfigDir()); err == nil && isReparsePoint(fi) {
			os.Remove(serviceConfigDir()) // a link: remove the link, never what it points to
		} else {
			os.RemoveAll(serviceConfigDir())
		}
	}
	report("FullControl agent", "Uninstalled. The agent no longer starts with Windows.", false)
	return nil
}

func status(port int) error {
	if ok, err := needAdmin("status"); !ok {
		return err
	}
	installed, state := serviceState()
	text := "not installed (it does not start with Windows)"
	if installed {
		text = "installed, " + stateText(state) + " (starts when the PC boots)"
		if port == 0 {
			if manager, err := mgr.Connect(); err == nil {
				if s, err := manager.OpenService(serviceName); err == nil {
					if cfg, err := s.Config(); err == nil {
						port, _ = portOf(cfg.BinaryPathName)
					}
					s.Close()
				}
				manager.Disconnect()
			}
		}
	}
	if port == 0 {
		port = defaultPort
	}
	dir := serviceConfigDir()
	token, err := loadOrCreateToken(filepath.Join(dir, "token.txt"))
	if err != nil {
		return err
	}
	_, fingerprint, err := loadOrCreateCert(dir)
	if err != nil {
		return err
	}
	return showPairing("FullControl agent "+version+": "+text+".", token, fingerprint, port)
}
