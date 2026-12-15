package main

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"
)

func TestPairingCodeHoldsEverythingThePhoneNeeds(t *testing.T) {
	token := strings.Repeat("ab", 32)
	fp := strings.Repeat("cd", 32)
	code := pairingCode([]string{"192.168.1.5", "100.101.102.103"}, 8443, token, fp)
	want := "FC1/" + strings.ToUpper(token) + "/" + strings.ToUpper(fp) + "/8443/192.168.1.5/100.101.102.103"
	if code != want {
		t.Fatalf("got %s", code)
	}
	// Only characters QR's compact alphanumeric mode has, so the code stays small.
	if !regexp.MustCompile(`^[0-9A-Z$%*+\-./: ]+$`).MatchString(code) {
		t.Fatalf("not alphanumeric-mode text: %s", code)
	}
}

func TestQRCodeIsBuiltAndRendered(t *testing.T) {
	code := pairingCode([]string{"10.0.0.2", "100.64.0.9"}, 8443, strings.Repeat("a", 64), strings.Repeat("b", 64))
	m, err := qrMatrix(code)
	if err != nil || len(m) < 21 {
		t.Fatalf("matrix: %v (%d)", err, len(m))
	}
	if len(m) > 55 { // 41 modules + the border at version 6; a bigger one means the compact mode was lost
		t.Errorf("the QR code is %d modules wide, expected a small one", len(m))
	}
	for _, row := range m {
		if len(row) != len(m) {
			t.Fatal("matrix is not square")
		}
	}
	if m[0][0] {
		t.Error("the quiet border must be blank")
	}
	data, err := qrPNG(m, 4)
	if err != nil || len(data) < 100 || string(data[1:4]) != "PNG" {
		t.Fatalf("png: %v", err)
	}
	if lines := strings.Count(qrText(m), "\n"); lines != (len(m)+1)/2 {
		t.Errorf("terminal drawing has %d lines for %d rows", lines, len(m))
	}
}

// A few percent of random payloads give a code that decoders struggle with. qrMatrix must have picked a variant that
// reads back, for any token and fingerprint.
func TestEveryPairingCodeReadsBack(t *testing.T) {
	for i := 0; i < 300; i++ {
		a, b := make([]byte, 32), make([]byte, 32)
		rand.Read(a)
		rand.Read(b)
		code := pairingCode([]string{"192.168.1.5", "100.101.102.103"}[:1+i%2], 8443, hex.EncodeToString(a), hex.EncodeToString(b))
		m, err := qrMatrix(code)
		if err != nil {
			t.Fatal(err)
		}
		if !readsBack(m, code) {
			t.Fatalf("code %d (%s) does not read back", i, code)
		}
	}
}
