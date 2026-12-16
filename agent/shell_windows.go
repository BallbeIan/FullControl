//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// osShell runs commands with cmd.exe as the signed-in user, in their home folder.
type osShell struct{}

func (osShell) Supported() bool { return true }

func (osShell) Run(command string, timeout time.Duration) shellResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, systemTool("cmd.exe"))
	// chcp 65001 makes cmd print UTF-8 instead of the old OEM code page; /S keeps the outer quotes from being mangled.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `cmd.exe /S /C "chcp 65001 >nul & ` + command + `"`}
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	return runCmd(ctx, cmd)
}

func init() { commandStarted = jobForCommand }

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
