//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	procLockWorkstn  = user32.NewProc("LockWorkStation")
	powrprof         = syscall.NewLazyDLL("powrprof.dll")
	procSetSuspendSt = powrprof.NewProc("SetSuspendState")
)

// osPower acts on this Windows PC. The agent runs as the signed-in user, so it can lock that user's session and
// shut the PC down (ordinary users are allowed to).
type osPower struct{}

func (osPower) Supported() bool { return true }

func (osPower) Do(action string) error {
	switch action {
	case "lock":
		if r, _, err := procLockWorkstn.Call(); r == 0 {
			return err
		}
	case "sleep":
		// hibernate=false, force=false, wakeupEventsDisabled=false
		if r, _, err := procSetSuspendSt.Call(0, 0, 0); r == 0 {
			return err
		}
	case "restart":
		return run("shutdown.exe", "/r", "/f", "/t", "0")
	case "shutdown":
		return run("shutdown.exe", "/s", "/f", "/t", "0")
	}
	return nil
}

// run starts a program without flashing a console window. /f closes apps that would otherwise block the shutdown,
// which is what the phone app warns about ("anything unsaved will be lost").
func run(name string, args ...string) error {
	cmd := exec.Command(systemTool(name), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
