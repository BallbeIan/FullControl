//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// osShell runs commands with cmd.exe as the signed-in user, in their home folder.
type osShell struct{}

func (osShell) Supported() bool { return true }

func (osShell) Run(command, shellName string, timeout time.Duration) shellResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var cmd *exec.Cmd
	if shellName == "powershell" {
		exe := systemTool("powershell.exe")
		cmd = exec.CommandContext(ctx, exe)
		// The command travels encoded (UTF-16, base64), so no quote or special character in it can be misread. Output as UTF-8 text
		// (not PowerShell's XML error format), no progress bars.
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `"` + exe + `" -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -OutputFormat Text -EncodedCommand ` + powershellEncode(command)}
	} else {
		cmd = exec.CommandContext(ctx, systemTool("cmd.exe"))
		// chcp 65001 makes cmd print UTF-8 instead of the old OEM code page; /S keeps the outer quotes from being mangled.
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `cmd.exe /S /C "chcp 65001 >nul & ` + command + `"`}
	}
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	return runCmd(ctx, cmd)
}

func init() { commandStarted = jobForCommand }

// powershellPrefix makes the output UTF-8 and silences progress bars, which would otherwise be printed as text.
const powershellPrefix = "$ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false); "

// powershellScript wraps the person's command so that everything it prints, errors included, comes out as plain text on the output
// (started with -EncodedCommand, PowerShell would otherwise write its errors to stderr as XML). Errors still make the exit code 1,
// and an explicit `exit N` or a failing program's exit code is kept.
func powershellScript(command string) string {
	return powershellPrefix + "$Error.Clear(); & {\n" + command + "\n} 2>&1 | Out-String -Stream -Width 200 | ForEach-Object { [Console]::Out.WriteLine($_) }; " +
		"if ($LASTEXITCODE) { exit $LASTEXITCODE } elseif ($Error.Count -gt 0) { exit 1 }"
}

// powershellEncode is what -EncodedCommand wants: the script as base64 of its UTF-16 little-endian bytes.
func powershellEncode(command string) string {
	units := utf16.Encode([]rune(powershellScript(command)))
	raw := make([]byte, 0, len(units)*2)
	for _, u := range units {
		raw = append(raw, byte(u), byte(u>>8))
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// jobForCommand puts a command in a job object, so that if it runs out of time everything it started (ping -t, a script's own
// children) is ended with it, not just cmd.exe. A command that finishes normally leaves what it started running, as before.
func jobForCommand(cmd *exec.Cmd) (terminate, release func()) {
	nothing := func() {}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nothing, nothing
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		windows.CloseHandle(job)
		return nothing, nothing
	}
	assigned := windows.AssignProcessToJobObject(job, process) == nil
	windows.CloseHandle(process)
	pid := cmd.Process.Pid
	return func() {
		if assigned {
			windows.TerminateJobObject(job, 1)
		} else {
			output("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)) // no job: end the whole tree by its first process instead
		}
	}, func() { windows.CloseHandle(job) }
}
