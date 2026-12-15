package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"time"
	"unicode/utf16"
)

const (
	taskName     = "FullControlAgent"
	firewallName = "FullControlAgent"
	exeName      = "fullcontrol-agent.exe"
)

// Where the phone may connect from: this network, and Tailscale (IPv4 and IPv6 ranges). Nothing else on the internet.
const firewallSources = "LocalSubnet,100.64.0.0/10,fd7a:115c:a1e0::/48"

func installDir() string { return filepath.Join(os.Getenv("ProgramFiles"), "FullControl") }

// output runs a program without a window and returns what it printed.
func output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func taskExists() bool {
	_, err := output("schtasks", "/query", "/tn", taskName)
	return err == nil
}

// taskXML describes the scheduled task that starts the agent when the user signs in. It runs with the user's own
// session (needed for screen and input) at the highest level they have (so input reaches administrator windows), never
// stops it after the default 72 hours, and restarts it if it ever crashes.
func taskXML(account, exePath string, port int) string {
	esc := func(s string) string {
		var b bytes.Buffer
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>FullControl agent: lets the FullControl phone app control this PC.</Description></RegistrationInfo>
  <Triggers>
    <LogonTrigger><Enabled>true</Enabled><UserId>` + esc(account) + `</UserId></LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author"><UserId>` + esc(account) + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>HighestAvailable</RunLevel></Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>7</Priority>
    <RestartOnFailure><Interval>PT1M</Interval><Count>999</Count></RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec><Command>` + esc(exePath) + `</Command><Arguments>-port ` + strconv.Itoa(port) + `</Arguments></Exec>
  </Actions>
</Task>
`
}

// portInTask reads the port back out of an installed task's definition.
var portPattern = regexp.MustCompile(`-port (\d+)`)

func portInTask() (int, bool) {
	out, err := output("schtasks", "/query", "/tn", taskName, "/xml")
	if err != nil {
		return 0, false
	}
	if m := portPattern.FindStringSubmatch(out); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n, true
		}
	}
	return 0, false
}

// writeUTF16 saves text as UTF-16 with a byte order mark, which is what Task Scheduler wants for XML files.
func writeUTF16(path, text string) error {
	units := utf16.Encode([]rune(text))
	buf := make([]byte, 0, 2+len(units)*2)
	buf = append(buf, 0xFF, 0xFE)
	for _, u := range units {
		buf = append(buf, byte(u), byte(u>>8))
	}
	return os.WriteFile(path, buf, 0o600)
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

// install copies the agent to Program Files, lets the phone's networks through the firewall, registers the sign-in
// task, and starts it. It needs administrator rights; without them it asks Windows for them and runs again.
func install(port int) error {
	if !isAdmin() {
		if hasConsole {
			return errors.New("run this in a terminal opened with \"Run as administrator\", or double-click the .exe and answer Yes")
		}
		args := []string{"install"}
		if port != 0 {
			args = append(args, "-port", strconv.Itoa(port))
		}
		return relaunchElevated(args...)
	}
	if port == 0 {
		port = defaultPort
		if p, ok := portInTask(); ok {
			port = p
		}
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}
	target := filepath.Join(installDir(), exeName)

	// Stop an older copy first, if there is one (but never ourselves).
	output("schtasks", "/end", "/tn", taskName)
	output("taskkill", "/f", "/fi", fmt.Sprintf("PID ne %d", os.Getpid()), "/im", exeName)
	if err := os.MkdirAll(installDir(), 0o755); err != nil {
		return err
	}
	if !samePath(self, target) {
		if err := copyFile(self, target); err != nil {
			return fmt.Errorf("could not copy the agent to %s: %w", target, err)
		}
	}

	// Make the token and certificate now, so they can be shown straight away.
	dir, err := configDir("")
	if err != nil {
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

	account := os.Getenv("USERDOMAIN") + `\` + os.Getenv("USERNAME")
	if u, err := user.Current(); err == nil {
		account = u.Username
	}
	xmlPath := filepath.Join(os.TempDir(), "fullcontrol-task.xml")
	if err := writeUTF16(xmlPath, taskXML(account, target, port)); err != nil {
		return err
	}
	defer os.Remove(xmlPath)
	if out, err := output("schtasks", "/create", "/tn", taskName, "/xml", xmlPath, "/f"); err != nil {
		return fmt.Errorf("could not create the start-up task: %s", out)
	}
	// Start it now too, so there is no need to sign out and in.
	output("schtasks", "/run", "/tn", taskName)

	report("FullControl agent",
		"Installed. The agent starts every time "+account+" signs in to Windows, and is starting now.\n\n"+pairingInfo(token, fingerprint, port), false)
	return nil
}

func samePath(a, b string) bool {
	ai, err1 := os.Stat(a)
	bi, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ai, bi)
}

// uninstall removes the sign-in task, the firewall rule and the installed copy. The token and certificate stay unless
// purge is set, so reinstalling keeps the phone paired.
func uninstall(purge bool) error {
	if !isAdmin() {
		if hasConsole {
			return errors.New("run this in a terminal opened with \"Run as administrator\"")
		}
		args := []string{"uninstall"}
		if purge {
			args = append(args, "-purge")
		}
		return relaunchElevated(args...)
	}
	output("schtasks", "/end", "/tn", taskName)
	output("taskkill", "/f", "/fi", fmt.Sprintf("PID ne %d", os.Getpid()), "/im", exeName)
	output("schtasks", "/delete", "/tn", taskName, "/f")
	output("netsh", "advfirewall", "firewall", "delete", "rule", "name="+firewallName)
	time.Sleep(500 * time.Millisecond)
	os.Remove(filepath.Join(installDir(), exeName)) // fails harmlessly if this is the copy that is running
	os.Remove(installDir())
	if purge {
		if dir, err := configDir(""); err == nil {
			os.RemoveAll(dir)
		}
	}
	report("FullControl agent", "Uninstalled. The agent no longer starts with Windows.", false)
	return nil
}

func status(port int) error {
	installed := taskExists()
	if port == 0 {
		port = defaultPort
		if p, ok := portInTask(); ok {
			port = p
		}
	}
	dir, err := configDir("")
	if err != nil {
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
	state := "not installed (it does not start with Windows)"
	if installed {
		state = "installed (starts when you sign in to Windows)"
	}
	report("FullControl agent", "FullControl agent "+version+": "+state+"\n\n"+pairingInfo(token, fingerprint, port), false)
	return nil
}
