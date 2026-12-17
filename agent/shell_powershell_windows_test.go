package main

import (
	"strings"
	"testing"
	"time"
)

func TestPowerShellRunsAndKeepsQuotesAndUnicode(t *testing.T) {
	res := osShell{}.Run(`Write-Output 'a "double" and it''s é ü 日本'; $PSVersionTable.PSVersion.Major`, "powershell", 30*time.Second)
	if res.ExitCode != 0 || !strings.Contains(res.Output, `a "double" and it's é ü 日本`) {
		t.Fatalf("exit %d, output %q", res.ExitCode, res.Output)
	}
}

func TestPowerShellErrorsAreTextAndSetTheExitCode(t *testing.T) {
	res := osShell{}.Run(`Get-Item C:\no\such\thing; exit 3`, "powershell", 30*time.Second)
	if res.ExitCode != 3 {
		t.Errorf("exit code %d, want 3", res.ExitCode)
	}
	if strings.Contains(res.Output, "CLIXML") || !strings.Contains(strings.ToLower(res.Output), "cannot find") {
		t.Errorf("the error was not plain text: %q", res.Output)
	}
}

func TestPowerShellKnowsItsHome(t *testing.T) {
	res := osShell{}.Run(`(Get-Location).Path`, "powershell", 30*time.Second)
	if res.ExitCode != 0 || strings.TrimSpace(res.Output) == "" {
		t.Fatalf("%+v", res)
	}
}

func TestCmdStillWorksAsBefore(t *testing.T) {
	res := osShell{}.Run(`echo hello & echo "two words"`, "cmd", 30*time.Second)
	if !strings.Contains(res.Output, "hello") || !strings.Contains(res.Output, `"two words"`) {
		t.Fatalf("%q", res.Output)
	}
}

func TestPowerShellErrorAloneGivesExitCodeOne(t *testing.T) {
	res := osShell{}.Run(`Get-Item C:\no\such\thing`, "powershell", 30*time.Second)
	if res.ExitCode != 1 || !strings.Contains(strings.ToLower(res.Output), "cannot find") {
		t.Errorf("%+v", res)
	}
	ok := osShell{}.Run(`Get-ChildItem C:\Windows | Select-Object -First 3 Name`, "powershell", 30*time.Second)
	if ok.ExitCode != 0 || !strings.Contains(ok.Output, "Name") {
		t.Errorf("a table: %+v", ok)
	}
	prog := osShell{}.Run(`cmd /c exit 7`, "powershell", 30*time.Second)
	if prog.ExitCode != 7 {
		t.Errorf("a program's exit code: %+v", prog)
	}
}
