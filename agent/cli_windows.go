package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	shell32           = syscall.NewLazyDLL("shell32.dll")
	procAttachConsole = kernel32.NewProc("AttachConsole")
	procMessageBox    = user32.NewProc("MessageBoxW")
	procShellExecute  = shell32.NewProc("ShellExecuteW")
	procSetConsoleCP  = kernel32.NewProc("SetConsoleOutputCP")
	procIsUserAdmin   = shell32.NewProc("IsUserAnAdmin")
)

// consoleOut is where text for the user goes: the terminal if the agent was started from one, otherwise nowhere
// (messages then appear as dialog boxes, see report).
var (
	consoleOut io.Writer = io.Discard
	hasConsole bool
	// quiet is set by -quiet (used by the installer): no dialogs, no pairing window. Terminal output is unaffected.
	quiet bool
)

// attachConsole lets a program built for the Windows GUI subsystem (no console window of its own) still print into the
// terminal that started it. If its output is already redirected to a file or pipe, that is used instead.
func attachConsole() {
	if h, err := syscall.GetStdHandle(syscall.STD_OUTPUT_HANDLE); err == nil && h != 0 && h != syscall.InvalidHandle {
		if t, _ := syscall.GetFileType(h); t != 0 {
			consoleOut, hasConsole = os.Stdout, true
			procSetConsoleCP.Call(65001) // so the QR code's block characters display
			return
		}
	}
	const attachParentProcess = ^uintptr(0)
	if r, _, _ := procAttachConsole.Call(attachParentProcess); r != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout, os.Stderr = f, f
			consoleOut, hasConsole = f, true
			procSetConsoleCP.Call(65001)
		}
	}
}

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func messageBox(title, text string, flags uintptr) uintptr {
	r, _, _ := procMessageBox.Call(0, uintptr(unsafe.Pointer(utf16Ptr(text))), uintptr(unsafe.Pointer(utf16Ptr(title))), flags)
	return r
}

// report tells the user something: printed in the terminal if there is one, otherwise a dialog box.
func report(title, text string, failed bool) {
	if hasConsole {
		fmt.Fprintln(consoleOut, text)
		return
	}
	if quiet {
		return
	}
	icon := uintptr(0x40) // information
	if failed {
		icon = 0x10 // error
	}
	messageBox(title, text, icon)
}

func askYesNo(title, text string) bool {
	const yesNo, question, idYes = 0x4, 0x20, 6
	return messageBox(title, text, yesNo|question) == idYes
}

func isAdmin() bool {
	r, _, _ := procIsUserAdmin.Call()
	return r != 0
}

// relaunchElevated starts this program again with the given command, after Windows' administrator permission prompt.
func relaunchElevated(args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	r, _, _ := procShellExecute.Call(0, uintptr(unsafe.Pointer(utf16Ptr("runas"))), uintptr(unsafe.Pointer(utf16Ptr(self))),
		uintptr(unsafe.Pointer(utf16Ptr(strings.Join(args, " ")))), 0, 1)
	if r <= 32 {
		return errors.New("administrator permission was not given")
	}
	return nil
}

// localAddresses lists this PC's usable IPv4 addresses (the ones the phone could connect to).
func localAddresses() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok {
			if ip := ipnet.IP.To4(); ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				out = append(out, ip.String())
			}
		}
	}
	return out
}

// showPairing presents how to add this PC to the phone: in a terminal it prints the details and a QR code made of
// block characters; otherwise (double-clicked) it opens a window with the QR code. The window deliberately doesn't show
// the token as text: it is scanned, not typed.
func showPairing(headline, token, fingerprint string, port int) error {
	if quiet && !hasConsole {
		return nil
	}
	name, _ := os.Hostname()
	hosts := localAddresses()
	matrix, err := qrMatrix(pairingCode(hosts, port, token, fingerprint))
	if err != nil {
		return err
	}
	if hasConsole {
		fmt.Fprintf(consoleOut, "%s\n\nIn the FullControl app choose Add a PC, then Scan QR code:\n\n%s\n", headline, qrText(matrix))
		fmt.Fprintf(consoleOut, "Or enter it by hand:\n%s\n", pairingText(name, hosts, port, token, fingerprint))
		return nil
	}
	caption := headline + "\n\nOn the phone: FullControl > Add a PC > Scan QR code.\nAnyone who scans this can control this PC, so close it when done."
	return showQRWindow("FullControl: add this PC", caption, matrix)
}

// runCommand handles `install`, `uninstall` and `status`. It returns the process exit code.
func runCommand(name string, args []string) int {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(consoleOut)
	port := flags.Int("port", 0, "port the agent listens on (default 8443, or what is already installed)")
	purge := flags.Bool("purge", false, "uninstall: also delete the token and certificate")
	flags.BoolVar(&quiet, "quiet", false, "show no dialogs or windows (for installers)")
	checkOnly := flags.Bool("check", false, "update: only say whether a newer version exists")
	assumeYes := flags.Bool("yes", false, "update: install without asking")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	var err error
	switch name {
	case "install":
		err = install(*port)
	case "uninstall":
		err = uninstall(*purge)
	case "status", "pair":
		err = status(*port)
	case "gui":
		return runGUI()
	case "update":
		err = update(updateOptions{checkOnly: *checkOnly, assumeYes: *assumeYes})
	default:
		report("FullControl agent", "Usage: fullcontrol-agent [-port N] [-dry-run]\n       fullcontrol-agent install | uninstall [-purge] | status | pair | update [-check] [-yes]", true)
		return 2
	}
	if err != nil {
		report("FullControl agent", err.Error(), true)
		return 1
	}
	return 0
}
