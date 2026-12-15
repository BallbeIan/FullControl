package main

import "syscall"

var getTickCount64 = syscall.NewLazyDLL("kernel32.dll").NewProc("GetTickCount64")

// uptimeSeconds returns how long Windows has been running.
func uptimeSeconds() int64 {
	ms, _, _ := getTickCount64.Call()
	return int64(ms) / 1000
}
