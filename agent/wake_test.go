package main

import (
	"strings"
	"testing"
)

func TestWakeReport(t *testing.T) {
	got := wakeReport("FAST|off\r\nON|Ethernet\r\nOFF|Wi-Fi|the driver did not accept it\r\n")
	for _, want := range []string{"switched on for: Ethernet", "Not possible for: Wi-Fi (the driver did not accept it)", "BIOS"} {
		if !strings.Contains(got, want) {
			t.Errorf("report %q lacks %q", got, want)
		}
	}
	if !strings.Contains(wakeReport("FAST|failed\nNONE\n"), "No connected network card") {
		t.Error("no card not reported")
	}
	if strings.Contains(wakeReport("FAST|off\nOFF|Ethernet|nope\n"), "BIOS") {
		t.Error("the firmware hint is only useful when something was switched on")
	}
}
