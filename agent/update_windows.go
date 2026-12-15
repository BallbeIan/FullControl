package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// signatureStatus asks Windows whether a file has a valid digital signature ("Valid", "NotSigned", "HashMismatch", ...).
func signatureStatus(file string) string {
	script := "(Get-AuthenticodeSignature -LiteralPath '" + strings.ReplaceAll(file, "'", "''") + "').Status"
	out, err := output("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	if err != nil {
		return "Unknown"
	}
	return strings.TrimSpace(out)
}

// checkSignaturePolicy refuses an update that is less trustworthy than what is installed: once this program is validly
// signed, the update must be too. Today's releases are unsigned, so they can update each other; the first signed release
// can be installed over an unsigned one, and from then on only signed ones.
func checkSignaturePolicy(currentExe, installer string) error {
	if signatureStatus(currentExe) != "Valid" {
		return nil
	}
	if s := signatureStatus(installer); s != "Valid" {
		return fmt.Errorf("this installation is code-signed but the update is not (%s), so it was not installed", s)
	}
	return nil
}

type updateOptions struct {
	checkOnly bool // only say whether there is a newer version
	assumeYes bool // do not ask before installing
}

// update looks for a newer release and, after asking, downloads and runs its installer. It never installs anything
// without a "yes" (from the person at the PC, or -yes on the command line).
func update(opts updateOptions) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	latest, newer, err := checkForUpdate(ctx)
	if err != nil {
		return err
	}
	if !newer {
		report("FullControl agent", fmt.Sprintf("FullControl agent %s is up to date (the newest release is %s).", version, latest), false)
		return nil
	}
	message := fmt.Sprintf("FullControl agent %s is available. This PC has %s.", latest, version)
	if opts.checkOnly {
		report("FullControl agent", message+" Run: fullcontrol-agent update", false)
		return nil
	}
	if installed, _ := serviceState(); !installed {
		return errors.New(message + " The agent is not installed as a service on this PC, so it can't update itself: download FullControl-agent-Setup-" +
			latest + ".exe from " + defaultReleasesURL + "/latest")
	}
	if !opts.assumeYes {
		question := message + "\n\nInstall it now? The agent restarts for a few seconds, and phones that are paired with this PC stay paired.\n\n" +
			"It is downloaded from the project's GitHub releases and checked against its published checksum."
		if self, _ := os.Executable(); signatureStatus(self) != "Valid" {
			question += "\n\nNote: this version is not code-signed, so Windows can't vouch for who made it."
		}
		if hasConsole {
			fmt.Fprintf(consoleOut, "%s\nContinue? [y/N] ", question)
			var answer string
			fmt.Fscanln(os.Stdin, &answer)
			if !strings.HasPrefix(strings.ToLower(answer), "y") {
				fmt.Fprintln(consoleOut, "Not updated.")
				return nil
			}
		} else if !askYesNo("FullControl agent", question) {
			return nil
		}
	}
	// Installing needs administrator rights. The answer above carries over to the elevated copy.
	if ok, err := needAdmin("update", "-yes"); !ok {
		return err
	}

	if err := startUpdate(ctx, latest, false); err != nil {
		return err
	}
	if hasConsole {
		fmt.Fprintf(consoleOut, "Installing FullControl agent %s. The agent restarts in a few seconds.\n", latest)
	}
	return nil
}

// checkForUpdate asks GitHub for the newest release and says whether it is newer than this program.
func checkForUpdate(ctx context.Context) (latest string, newer bool, err error) {
	tag, err := sourceFromEnvironment().latestVersion(ctx)
	if err != nil {
		return "", false, err
	}
	latest = strings.TrimPrefix(tag, "v")
	return latest, isNewer(latest, version), nil
}

// startUpdate downloads the installer of release `latest`, checks it, and starts it. The installer replaces this very
// program, so it runs on its own after we exit: detached, with a progress window and no questions. It stops the
// service, installs, and starts the service again, keeping the pairing. With reopen it also opens the app again.
func startUpdate(ctx context.Context, latest string, reopen bool) error {
	dir, err := os.MkdirTemp("", "fullcontrol-update-")
	if err != nil {
		return err
	}
	installer, err := sourceFromEnvironment().downloadInstaller(ctx, "v"+latest, dir)
	if err != nil {
		os.RemoveAll(dir)
		return err
	}
	self, _ := os.Executable()
	if err := checkSignaturePolicy(self, installer); err != nil {
		os.RemoveAll(dir)
		return err
	}
	args := []string{"/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/CLOSEAPPLICATIONS"}
	if reopen {
		args = append(args, "/launchapp=1")
	}
	cmd := exec.Command(installer, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("could not start the installer: %w", err)
	}
	cmd.Process.Release()
	return nil
}
