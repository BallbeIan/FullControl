package main

import (
	"fmt"
	"strings"
)

// wakeReport explains the script's output. Pure text work, so it is tested on any system.
func wakeReport(out string) string {
	var on, off []string
	fast := ""
	none := false
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		switch f[0] {
		case "ON":
			if len(f) > 1 {
				on = append(on, f[1])
			}
		case "OFF":
			if len(f) > 2 {
				off = append(off, f[1]+" ("+f[2]+")")
			}
		case "FAST":
			if len(f) > 1 {
				fast = f[1]
			}
		case "NONE":
			none = true
		}
	}
	var parts []string
	switch {
	case none:
		parts = append(parts, "No connected network card was found.")
	case len(on) > 0:
		parts = append(parts, fmt.Sprintf("Wake-on-LAN is switched on for: %s.", strings.Join(on, ", ")))
	}
	if len(off) > 0 {
		parts = append(parts, "Not possible for: "+strings.Join(off, ", ")+".")
	}
	if fast == "failed" {
		parts = append(parts, "Fast Startup could not be turned off; do it in Power Options (\"Choose what the power buttons do\").")
	}
	if len(on) > 0 {
		parts = append(parts, "One more thing only the PC's firmware can do: switch on \"Wake on LAN\" (or \"Power on by PCI-E\") in the BIOS/UEFI settings. A wired (Ethernet) connection is needed.")
	}
	return strings.Join(parts, " ")
}
