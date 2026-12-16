package main

import (
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

// maxConnections is how many connections the agent serves at once. It is far more than a phone needs (a picture stream, its
// acknowledgements and a few requests), and it stops a peer that has no token from using up the PC's sockets.
const maxConnections = 128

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

// limitListener makes Accept wait while [max] connections are open.
func limitListener(l net.Listener, max int) net.Listener {
	return &limited{Listener: l, slots: make(chan struct{}, max)}
}

type limited struct {
	net.Listener
	slots chan struct{}
}

func (l *limited) Accept() (net.Conn, error) {
	l.slots <- struct{}{}
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	return &limitedConn{Conn: c, release: func() { <-l.slots }}, nil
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
