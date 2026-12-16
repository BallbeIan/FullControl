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
	go srv.Serve(tls.NewListener(limitListener(ln, 4, 4), srv.TLSConfig))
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

func TestOnePeerCannotUseUpAllTheConnections(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	l := limitListener(ln, 10, 2) // at most 2 from one address
	defer l.Close()
	accepted := make(chan net.Conn, 10)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	var dialed []net.Conn
	for i := 0; i < 5; i++ { // five connections from 127.0.0.1
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		dialed = append(dialed, c)
		defer c.Close()
	}
	time.Sleep(300 * time.Millisecond)
	if got := len(accepted); got != 2 {
		t.Fatalf("%d connections were accepted from one address, want 2", got)
	}
	// the rest were closed straight away, not left waiting
	closed := 0
	for _, c := range dialed {
		c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		if _, err := c.Read(make([]byte, 1)); err != nil {
			if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
				closed++
			}
		}
	}
	if closed != 3 {
		t.Errorf("%d of the 5 were closed, want 3", closed)
	}
	// a slot frees up when one is closed
	(<-accepted).Close()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case <-accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("no connection was accepted after one was closed")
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
