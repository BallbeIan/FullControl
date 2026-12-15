package main

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

type taskDoc struct {
	Triggers struct {
		Logon struct {
			UserID string `xml:"UserId"`
		} `xml:"LogonTrigger"`
	} `xml:"Triggers"`
	Principals struct {
		Principal struct {
			UserID    string `xml:"UserId"`
			LogonType string
			RunLevel  string
		}
	}
	Settings struct {
		ExecutionTimeLimit string
		Restart            struct{ Count int } `xml:"RestartOnFailure"`
		Battery            string              `xml:"DisallowStartIfOnBatteries"`
	}
	Actions struct {
		Exec struct{ Command, Arguments string }
	}
}

func parseTask(t *testing.T, doc string) taskDoc {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(doc))
	// The file says UTF-16 (what Task Scheduler wants on disk); here it is still a Go string, so read it as is.
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	var d taskDoc
	if err := dec.Decode(&d); err != nil {
		t.Fatalf("task XML is not well formed: %v\n%s", err, doc)
	}
	return d
}

func TestTaskXMLRunsTheAgentAtLogonForever(t *testing.T) {
	d := parseTask(t, taskXML(`PC\alice`, `C:\Program Files\FullControl\fullcontrol-agent.exe`, 8443))
	if d.Triggers.Logon.UserID != `PC\alice` || d.Principals.Principal.UserID != `PC\alice` {
		t.Fatalf("wrong user: %+v", d)
	}
	if d.Principals.Principal.LogonType != "InteractiveToken" {
		t.Fatal("must run in the user's own session or screen and input won't work")
	}
	if d.Principals.Principal.RunLevel != "HighestAvailable" {
		t.Fatal("should run elevated so input reaches administrator windows")
	}
	if d.Settings.ExecutionTimeLimit != "PT0S" {
		t.Fatalf("Windows would stop the agent after 72 hours unless the limit is PT0S, got %q", d.Settings.ExecutionTimeLimit)
	}
	if d.Settings.Restart.Count < 1 || d.Settings.Battery != "false" {
		t.Fatalf("should restart after a crash and run on battery: %+v", d.Settings)
	}
	if d.Actions.Exec.Command != `C:\Program Files\FullControl\fullcontrol-agent.exe` || d.Actions.Exec.Arguments != "-port 8443" {
		t.Fatalf("wrong command: %+v", d.Actions.Exec)
	}
}

func TestTaskXMLEscapesSpecialCharacters(t *testing.T) {
	d := parseTask(t, taskXML(`A&B\<me>`, `C:\Tom & Jerry\agent.exe`, 9000))
	if d.Principals.Principal.UserID != `A&B\<me>` || d.Actions.Exec.Command != `C:\Tom & Jerry\agent.exe` {
		t.Fatalf("not escaped correctly: %+v", d)
	}
	if d.Actions.Exec.Arguments != "-port 9000" {
		t.Fatalf("got %q", d.Actions.Exec.Arguments)
	}
}

func TestPortCanBeReadBackFromTheTask(t *testing.T) {
	m := portPattern.FindStringSubmatch(taskXML("u", `C:\a.exe`, 12345))
	if m == nil || m[1] != "12345" {
		t.Fatalf("got %v", m)
	}
}
