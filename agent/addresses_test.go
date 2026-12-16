package main

import "testing"

func TestPlainHostname(t *testing.T) {
	for name, want := range map[string]bool{
		"DESKTOP-ABC": true, "pc1": true, "my.pc": true,
		"my_pc": false, "bad name": false, "": false, "-lead": false, "ünï": false,
	} {
		if plainHostname.MatchString(name) != want {
			t.Errorf("%q: want %v", name, want)
		}
	}
}
