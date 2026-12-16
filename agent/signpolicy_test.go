package main

import "testing"

func TestUpdatePolicy(t *testing.T) {
	ours := signature{"Valid", "CN=quietloop"}
	for name, c := range map[string]struct {
		installed, update signature
		ok                bool
	}{
		"unsigned installation takes an unsigned update":          {signature{"NotSigned", ""}, signature{"NotSigned", ""}, true},
		"unsigned installation takes a signed update":             {signature{"NotSigned", ""}, ours, true},
		"signed installation takes the same publisher":            {ours, ours, true},
		"signed installation refuses an unsigned update":          {ours, signature{"NotSigned", ""}, false},
		"signed installation refuses a tampered update":           {ours, signature{"HashMismatch", "CN=quietloop"}, false},
		"signed installation refuses another publisher":           {ours, signature{"Valid", "CN=someone else"}, false},
		"signed installation refuses an update with no publisher": {ours, signature{"Valid", ""}, false},
		"an installation that cannot be checked refuses":          {signature{"Unknown", ""}, ours, false},
	} {
		if err := updatePolicy(c.installed, c.update); (err == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", name, err, c.ok)
		}
	}
}
