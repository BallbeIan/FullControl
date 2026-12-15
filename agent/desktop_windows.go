package main

import (
	"runtime"
	"syscall"
)

var (
	procOpenInputDesktop    = user32.NewProc("OpenInputDesktop")
	procSetThreadDesktop    = user32.NewProc("SetThreadDesktop")
	procGetThreadDesktop    = user32.NewProc("GetThreadDesktop")
	procCloseDesktop        = user32.NewProc("CloseDesktop")
	procGetCurrentThreadIDK = kernel32.NewProc("GetCurrentThreadId")
)

const genericAll = 0x10000000

// withInputDesktop runs fn on whichever desktop is in front right now. Windows has several: the user's own desktop,
// the sign-in and lock screen, and the dimmed one behind permission (UAC) prompts. A program only sees and controls the
// desktop its thread is attached to, so before each capture or click we attach to the one the user is looking at.
// That works when running as SYSTEM (the service's helper); for an ordinary user the secure desktops are off limits, so
// we quietly stay where we are.
func withInputDesktop(fn func()) error {
	runtime.LockOSThread() // the attachment belongs to the OS thread, so don't let Go move us
	defer runtime.UnlockOSThread()

	input, _, _ := procOpenInputDesktop.Call(0, 0, genericAll)
	if input == 0 {
		fn()
		return nil
	}
	defer procCloseDesktop.Call(input)

	tid, _, _ := procGetCurrentThreadIDK.Call()
	previous, _, _ := procGetThreadDesktop.Call(tid)
	if r, _, err := procSetThreadDesktop.Call(input); r == 0 {
		if err != syscall.Errno(0) {
			// could not attach; still try on the current desktop
			fn()
			return nil
		}
	} else if previous != 0 {
		defer procSetThreadDesktop.Call(previous)
	}
	fn()
	return nil
}
