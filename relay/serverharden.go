package main

import (
	"net"
	"sync"
)

// limitListener closes a new connection beyond [total] open ones, or beyond [perPeer] from one address, at once (never queues), so
// one device on the network cannot use up the room.
func limitListener(l net.Listener, total, perPeer int) net.Listener {
	return &limited{Listener: l, total: total, perPeer: perPeer, peers: map[string]int{}}
}

type limited struct {
	net.Listener
	total, perPeer int
	mu             sync.Mutex
	open           int
	peers          map[string]int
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
