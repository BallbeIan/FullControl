package main

import (
	"os"
	"testing"
)

// The real Windows clipboard, round trip (skips where Windows gives no clipboard, e.g. a locked session).
func TestRealClipboardRoundTrip(t *testing.T) {
	c := osClipboard{}
	want := "FullControl test: héllo 🙂\nsecond line"
	if err := c.Set(want); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("the clipboard should work on a CI runner: %v", err)
		}
		t.Skipf("no clipboard available here: %v", err)
	}
	got, err := c.Get()
	if err != nil || got != want {
		t.Fatalf("got %q, %v; wanted %q", got, err, want)
	}
	if err := c.Set(""); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Get(); got != "" {
		t.Fatalf("an emptied clipboard gave %q", got)
	}
}
