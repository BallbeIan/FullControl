package main

import (
	"strings"
	"testing"
	"time"
)

func TestPowerShellRunsAndKeepsQuotesAndUnicode(t *testing.T) {
	res := osShell{}.Run(`Write-Output "a 'quoted' \"word\" é ü 日本"; $PSVersionTable.PSVersion.Major`, "powershell", 30*time.Second)
	if res.ExitCode != 0 || !strings.Contains(res.Output, `a 'quoted' "word" é ü 日本`) {
		t.Fatalf("exit %d, output %q", res.ExitCode, res.Output)
	}
}

func TestPowerShellErrorsAreTextAndSetTheExitCode(t *testing.T) {
	res := osShell{}.Run(`Get-Item C:\no\such\thing; exit 3`, "powershell", 30*time.Second)
	if res.ExitCode != 3 {
		t.Errorf("exit code %d, want 3", res.ExitCode)
	}
	if strings.Contains(res.Output, "CLIXML") || !strings.Contains(res.Output, "no\\such") && !strings.Contains(strings.ToLower(res.Output), "cannot find") {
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
