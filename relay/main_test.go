package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMagicPacket(t *testing.T) {
	mac, _ := net.ParseMAC("aa:bb:cc:dd:ee:ff")
	p := magicPacket(mac)
	if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xFF}, 6)) || !bytes.Equal(p[96:], mac) {
		t.Fatalf("bad packet %x", p)
	}
}

func do(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestWakeNeedsTheTokenAndAValidAddress(t *testing.T) {
	var got [][]net.HardwareAddr
	h := newHandler("secret", func(m []net.HardwareAddr) (int, error) { got = append(got, m); return 1, nil })
	if w := do(h, "POST", "/wake", "", `{"macs":["aa:bb:cc:dd:ee:ff"]}`); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}
	if w := do(h, "POST", "/wake", "wrong", `{"macs":["aa:bb:cc:dd:ee:ff"]}`); w.Code != 401 {
		t.Errorf("wrong token: %d", w.Code)
	}
	if len(got) != 0 {
		t.Fatal("something was sent without a valid token")
	}
	for _, bad := range []string{`{"macs":[]}`, `{"macs":["nope"]}`, `{"macs":["aa:bb:cc:dd:ee"]}`, `garbage`, `{"macs":["aa:bb:cc:dd:ee:ff;rm"]}`,
		`{"macs":["a:a:a:a:a:a","a:a:a:a:a:a","a:a:a:a:a:a","a:a:a:a:a:a","a:a:a:a:a:a","a:a:a:a:a:a","a:a:a:a:a:a","a:a:a:a:a:a","a:a:a:a:a:a"]}`} {
		if w := do(h, "POST", "/wake", "secret", bad); w.Code != 400 {
			t.Errorf("%s: %d, want 400", bad, w.Code)
		}
	}
	if w := do(h, "POST", "/wake", "secret", `{"macs":["AA-BB-CC-DD-EE-FF"]}`); w.Code != 200 || len(got) != 1 || got[0][0].String() != "aa:bb:cc:dd:ee:ff" {
		t.Errorf("a good request: %d %v", w.Code, got)
	}
	if w := do(h, "GET", "/info", "secret", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "relay") {
		t.Errorf("info: %d %s", w.Code, w.Body)
	}
	if w := do(h, "GET", "/wake", "secret", ""); w.Code != 405 {
		t.Errorf("GET /wake: %d", w.Code)
	}
	if w := do(h, "GET", "/anything-else", "secret", ""); w.Code != 404 {
		t.Errorf("other path: %d", w.Code)
	}
}

func TestWakeIsRateLimited(t *testing.T) {
	h := newHandler("s", func(m []net.HardwareAddr) (int, error) { return 1, nil })
	last := 0
	for i := 0; i < 31; i++ {
		last = do(h, "POST", "/wake", "s", `{"macs":["aa:bb:cc:dd:ee:ff"]}`).Code
	}
	if last != 429 {
		t.Errorf("the 31st request in a minute got %d, want 429", last)
	}
}

func TestPacketsReallyArrive(t *testing.T) {
	rx, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer rx.Close()
	mac, _ := net.ParseMAC("01:23:45:67:89:ab")
	// send to loopback as if it were the broadcast address (broadcast to 255.255.255.255 may not be routable in a sandbox)
	go sendTo([]net.HardwareAddr{mac}, []target{{from: net.IPv4(127, 0, 0, 1), to: net.IPv4(127, 0, 0, 1)}}, []int{rx.LocalAddr().(*net.UDPAddr).Port})
	rx.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 200)
	n, _, err := rx.ReadFromUDP(buf)
	if err != nil || !bytes.Equal(buf[:n], magicPacket(mac)) {
		t.Fatalf("read %d bytes, err %v", n, err)
	}
}

func TestTailscaleAndLoopbackAreNotUsedToBroadcast(t *testing.T) {
	for _, tg := range broadcastTargets() {
		if tg.from[0] == 127 || (tg.from[0] == 100 && tg.from[1]&0xC0 == 0x40) {
			t.Errorf("sending from %v", tg.from)
		}
	}
}

func TestOnePeerCannotUseUpTheConnections(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	l := limitListener(ln, 10, 2)
	defer l.Close()
	acc := make(chan net.Conn, 10)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			acc <- c
		}
	}()
	for i := 0; i < 5; i++ {
		c, _ := net.Dial("tcp", ln.Addr().String())
		defer c.Close()
	}
	time.Sleep(300 * time.Millisecond)
	if len(acc) != 2 {
		t.Fatalf("%d accepted from one address, want 2", len(acc))
	}
}

func TestPairingCodeIsTheAppsFormat(t *testing.T) {
	tok, fp := strings.Repeat("a", 64), strings.Repeat("b", 64)
	got := pairingCode([]string{"100.64.0.5", "pve"}, 9443, tok, fp)
	want := "FW1/" + strings.ToUpper(tok) + "/" + strings.ToUpper(fp) + "/9443/100.64.0.5/PVE"
	if got != want {
		t.Errorf("%s", got)
	}
	m, err := qrMatrix(got)
	if err != nil || len(m) < 20 || !readsBack(m, got) {
		t.Errorf("the code does not read back: %v", err)
	}
}

func TestTokenAndCertificateSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	t1, _ := loadOrCreateToken(dir + "/token.txt")
	_, f1, err := loadOrCreateCert(dir)
	if err != nil {
		t.Fatal(err)
	}
	t2, _ := loadOrCreateToken(dir + "/token.txt")
	_, f2, _ := loadOrCreateCert(dir)
	if t1 != t2 || f1 != f2 || len(t1) != 64 {
		t.Error("the token or certificate changed between runs")
	}
}
