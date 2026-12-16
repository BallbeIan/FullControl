package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCredentialsAreKeptAndOnlyMadeWhenMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token.txt")
	a, err := loadOrCreateToken(path)
	if err != nil || len(a) != 64 {
		t.Fatalf("token %q, %v", a, err)
	}
	if b, _ := loadOrCreateToken(path); b != a {
		t.Fatal("the token changed")
	}
	_, f1, err := loadOrCreateCert(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, f2, _ := loadOrCreateCert(dir)
	if f1 != f2 {
		t.Fatal("the certificate changed")
	}
}

func TestAnUnreadableTokenIsNeverReplaced(t *testing.T) {
	// a directory where the file should be: reading it fails, but not with "does not exist"
	dir := t.TempDir()
	path := filepath.Join(dir, "token.txt")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if tok, err := loadOrCreateToken(path); err == nil {
		t.Fatalf("made a new token %q although the old one could not be read", tok)
	}
}
