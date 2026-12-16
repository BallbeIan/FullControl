package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// signatureOf asks Windows whether a file has a valid digital signature, and who signed it.
func signatureOf(file string) signature {
	script := safeModules + "$s = Get-AuthenticodeSignature -LiteralPath '" + strings.ReplaceAll(file, "'", "''") +
		"'; 'STATUS:' + $s.Status; 'SUBJECT:' + $s.SignerCertificate.Subject"
	out, err := output("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	if err != nil {
		return signature{status: "Unknown"}
	}
	sig := signature{status: "Unknown"}
	// Only the marked lines count: PowerShell may print warnings or progress text around them.
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		switch {
		case strings.HasPrefix(line, "STATUS:"):
			sig.status = strings.TrimSpace(strings.TrimPrefix(line, "STATUS:"))
		case strings.HasPrefix(line, "SUBJECT:"):
			sig.subject = strings.TrimSpace(strings.TrimPrefix(line, "SUBJECT:"))
		}
	}
	return sig
}

// checkSignaturePolicy applies updatePolicy to the installed program (the copy in Program Files, not whichever copy happens to be
// running) and the downloaded installer.
func checkSignaturePolicy(currentExe, installer string) error {
	installed := filepath.Join(installDir(), exeName)
	if !fileExists(installed) {
		installed = currentExe
	}
	return updatePolicy(signatureOf(installed), signatureOf(installer))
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
		if self, _ := os.Executable(); signatureOf(self).status != "Valid" {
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
	// The installer is about to run with administrator rights, so it is downloaded, checked and started from a folder that only
	// SYSTEM and Administrators can write to (a user's temp folder would let any program of theirs swap the file in between).
	base := filepath.Join(serviceConfigDir(), "updates")
	if err := ensureSecureDir(serviceConfigDir()); err != nil {
		return err
	}
	os.RemoveAll(base) // what an earlier update left behind
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(base, "v")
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
