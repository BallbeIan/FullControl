package main

import (
	"strings"
	"testing"
	"time"
)

func TestATimedOutCommandTakesItsChildrenWithIt(t *testing.T) {
	// cmd.exe starts ping, which would run for 37 pings (about 36 s); the command is given 1 s
	res := osShell{}.Run("ping -n 37 127.0.0.1 >nul", "cmd", time.Second)
	if !res.TimedOut {
		t.Fatalf("expected a timeout: %+v", res)
	}
	time.Sleep(500 * time.Millisecond)
	out, err := output("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`(Get-CimInstance Win32_Process -Filter "Name='PING.EXE'" | Where-Object { $_.CommandLine -like '*-n 37*' } | Measure-Object).Count`)
	if err != nil {
		t.Skipf("could not list processes: %v", err)
	}
	if strings.TrimSpace(out) != "0" {
		t.Errorf("the command's child process is still running (%s)", strings.TrimSpace(out))
	}
}
