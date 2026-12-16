package main

import (
	"crypto/tls"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStreamsSurviveTheHardening(t *testing.T) {
	// A response that lasts longer than the idle limits must not be cut short.
	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 5; i++ {
			w.Write([]byte("x"))
			w.(http.Flusher).Flush()
			time.Sleep(150 * time.Millisecond)
		}
	})
	srv := &http.Server{Handler: mux, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13}}
	hardenServer(srv)
	cert, _, _ := loadOrCreateCert(t.TempDir())
	srv.TLSConfig.Certificates = []tls.Certificate{cert}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	go srv.Serve(tls.NewListener(limitListener(ln, 4), srv.TLSConfig))
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err := client.Get("https://" + ln.Addr().String() + "/slow")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 16)
	total := 0
	for {
		n, err := resp.Body.Read(buf)
		total += n
		if err != nil {
			break
		}
	}
	if total != 5 {
		t.Fatalf("got %d bytes of 5: the response was cut short", total)
	}
}

func TestLimitListenerWaitsForAFreeSlot(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	l := limitListener(ln, 1)
	defer l.Close()
	var dialed []net.Conn
	for i := 0; i < 2; i++ {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		dialed = append(dialed, c)
		defer c.Close()
	}
	first, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan net.Conn, 1)
	go func() { c, _ := l.Accept(); got <- c }()
	select {
	case <-got:
		t.Fatal("the second connection was accepted although the limit is 1")
	case <-time.After(200 * time.Millisecond):
	}
	first.Close()
	select {
	case c := <-got:
		if c == nil {
			t.Fatal("no connection")
		}
		c.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("the second connection was not accepted after the first closed")
	}
}

func TestLogFileStaysSmall(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.log")
	l, err := openLogFile(path, 1000)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	line := strings.Repeat("a", 99) + "\n"
	for i := 0; i < 500; i++ { // 50 KB written
		if _, err := l.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	var total int64
	for _, name := range []string{"agent.log", "agent.log.1"} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		total += st.Size()
	}
	if total > 2000 {
		t.Fatalf("the log files take %d bytes, want at most 2000", total)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("expected two files, got %d", len(entries))
	}
}
