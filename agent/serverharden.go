package main

import (
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

// maxConnections is how many connections the agent serves at once, and maxPerPeer how many of them one address may hold. A phone
// needs a handful (a picture stream, its acknowledgements, a few requests). The per-address limit means one rogue device on the
// network can use up only its own share and never locks the phone out; a connection over a limit is closed at once (not queued).
const (
	maxConnections = 256
	maxPerPeer     = 24
)

// hardenServer limits what a peer that has not authenticated can do to the server. (A peer that connects and says nothing is already
// dropped: net/http uses ReadHeaderTimeout as the TLS handshake timeout too.)
func hardenServer(srv *http.Server) {
	srv.ReadHeaderTimeout = 10 * time.Second
	srv.IdleTimeout = 2 * time.Minute
	srv.MaxHeaderBytes = 32 << 10
	// A bad handshake is logged by net/http for every attempt, and the peer needs no token to cause one: left alone, the log file
	// would be a way to fill the disk.
	srv.ErrorLog = log.New(io.Discard, "", 0)
}

// limitListener closes new connections beyond [total] open ones, or beyond [perPeer] from one address.
func limitListener(l net.Listener, total, perPeer int) net.Listener {
	return &limited{Listener: l, total: total, perPeer: perPeer, peers: map[string]int{}}
}

type limited struct {
	net.Listener
	total, perPeer int

	mu    sync.Mutex
	open  int
	peers map[string]int
}

func (l *limited) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		peer, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		l.mu.Lock()
		if l.open >= l.total || l.peers[peer] >= l.perPeer {
			l.mu.Unlock()
			c.Close()
			continue
		}
		l.open++
		l.peers[peer]++
		l.mu.Unlock()
		return &limitedConn{Conn: c, release: func() {
			l.mu.Lock()
			l.open--
			if l.peers[peer]--; l.peers[peer] <= 0 {
				delete(l.peers, peer)
			}
			l.mu.Unlock()
		}}, nil
	}
}

type limitedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}
