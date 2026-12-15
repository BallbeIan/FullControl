package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestPairingLinkHoldsEverythingThePhoneNeeds(t *testing.T) {
	token := strings.Repeat("ab", 32)
	fp := strings.Repeat("cd", 32)
	link := pairingLink("Tom's PC & more", []string{"192.168.1.5", "100.101.102.103"}, 8443, token, fp)
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "fullcontrol" || u.Host != "pair" {
		t.Fatalf("bad link %q: %v", link, err)
	}
	q := u.Query()
	if q.Get("name") != "Tom's PC & more" || q.Get("port") != "8443" || q.Get("token") != token || q.Get("fp") != fp {
		t.Fatalf("fields lost: %v", q)
	}
	if hosts := q["host"]; len(hosts) != 2 || hosts[0] != "192.168.1.5" || hosts[1] != "100.101.102.103" {
		t.Fatalf("hosts: %v", hosts)
	}
}

func TestQRCodeIsBuiltAndRendered(t *testing.T) {
	link := pairingLink("pc", []string{"10.0.0.2"}, 8443, strings.Repeat("a", 64), strings.Repeat("b", 64))
	m, err := qrMatrix(link)
	if err != nil || len(m) < 21 {
		t.Fatalf("matrix: %v (%d)", err, len(m))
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
