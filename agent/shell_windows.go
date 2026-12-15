//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// osShell runs commands with cmd.exe as the signed-in user, in their home folder.
type osShell struct{}

func (osShell) Supported() bool { return true }

func (osShell) Run(command string, timeout time.Duration) shellResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd.exe")
	// chcp 65001 makes cmd print UTF-8 instead of the old OEM code page; /S keeps the outer quotes from being mangled.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `cmd.exe /S /C "chcp 65001 >nul & ` + command + `"`}
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	return runCmd(ctx, cmd)
}
