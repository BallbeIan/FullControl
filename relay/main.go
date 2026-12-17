// fullcontrol-relay: a tiny program for an always-on Linux machine (a Proxmox host, a Raspberry Pi...) that sends Wake-on-LAN packets
// for the FullControl phone app. A phone that is away from home (on Tailscale, say) cannot wake a sleeping PC itself, because a
// wake packet is a broadcast that stays on the local network. The phone asks this program, over HTTPS with a secret token, and this
// program broadcasts the packet on the home network. It can do nothing else.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var version = "dev"

func main() {
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dir := fs.String("dir", "/etc/fullcontrol-relay", "where the token and certificate are kept")
	port := fs.Int("port", 9443, "port to listen on")
	fs.Parse(args)

	switch cmd {
	case "serve":
		if err := serve(*dir, *port); err != nil {
			log.Fatal(err)
		}
	case "pair":
		if err := pair(*dir, *port); err != nil {
			log.Fatal(err)
		}
	case "new-token":
		if err := os.MkdirAll(*dir, 0o700); err != nil {
			log.Fatal(err)
		}
		t, err := newToken()
		if err == nil {
			err = writeToken(filepath.Join(*dir, "token.txt"), t)
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("A new token was created. Restart the service (systemctl restart fullcontrol-relay), then run `pair` and scan the new code on every phone.")
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprintln(os.Stderr, "usage: fullcontrol-relay [serve|pair|new-token|version] [-dir D] [-port N]")
		os.Exit(2)
	}
}

func serve(dir string, port int) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	token, err := loadOrCreateToken(filepath.Join(dir, "token.txt"))
	if err != nil {
		return err
	}
	cert, _, err := loadOrCreateCert(dir)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           newHandler(token, sendMagic),
		TLSConfig:         tlsConfig(cert),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	log.Printf("fullcontrol-relay %s listening on port %d", version, port)
	return srv.ServeTLS(limitListener(ln, 64, 8), "", "")
}

var macPattern = regexp.MustCompile(`^[0-9A-Fa-f]{2}([:-][0-9A-Fa-f]{2}){5}$`)

// sender is how packets get out; tests replace it.
type sender func(macs []net.HardwareAddr) (int, error)

func newHandler(token string, send sender) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"relay": true, "version": version})
	})
	var mu sync.Mutex
	var recent []time.Time // wake requests in the last minute
	mux.HandleFunc("POST /wake", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Macs []string `json:"macs"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil || len(req.Macs) == 0 || len(req.Macs) > 8 {
			http.Error(w, "send {\"macs\":[\"aa:bb:cc:dd:ee:ff\"]} (1 to 8 addresses)", http.StatusBadRequest)
			return
		}
		var macs []net.HardwareAddr
		for _, m := range req.Macs {
			if !macPattern.MatchString(m) {
				http.Error(w, "not a hardware address: "+m, http.StatusBadRequest)
				return
			}
			hw, _ := net.ParseMAC(strings.ReplaceAll(m, "-", ":"))
			macs = append(macs, hw)
		}
		mu.Lock()
		now := time.Now()
		keep := recent[:0]
		for _, t := range recent {
			if now.Sub(t) < time.Minute {
				keep = append(keep, t)
			}
		}
		recent = keep
		if len(recent) >= 30 {
			mu.Unlock()
			http.Error(w, "too many wake requests, try again in a minute", http.StatusTooManyRequests)
			return
		}
		recent = append(recent, now)
		mu.Unlock()
		n, err := send(macs)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		log.Printf("woke %d address(es) on %d network(s)", len(macs), n)
		writeJSON(w, map[string]any{"sent": len(macs), "networks": n})
	})
	return requireToken(token, mux)
}

func requireToken(token string, next http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			time.Sleep(300 * time.Millisecond) // slows down guessing
			w.Header().Set("Connection", "close")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// magicPacket is six 0xFF bytes then the hardware address sixteen times.
func magicPacket(mac net.HardwareAddr) []byte {
	p := make([]byte, 0, 102)
	for i := 0; i < 6; i++ {
		p = append(p, 0xFF)
	}
	for i := 0; i < 16; i++ {
		p = append(p, mac...)
	}
	return p
}

// broadcastTargets lists, for every local network the machine is on, the address that reaches everyone there, with the local address
// to send from. The VPN's own interface (Tailscale) and loopback are left out: a wake packet has to go out on the home network.
func broadcastTargets() []target {
	var out []target
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil {
				continue
			}
			ip := ipn.IP.To4()
			if ip[0] == 100 && ip[1]&0xC0 == 0x40 { // 100.64.0.0/10: Tailscale
				continue
			}
			mask := ipn.Mask
			if len(mask) == 16 {
				mask = mask[12:]
			}
			b := make(net.IP, 4)
			for i := range b {
				b[i] = ip[i] | ^mask[i]
			}
			out = append(out, target{from: ip, to: b})
		}
	}
	return out
}

type target struct{ from, to net.IP }

// sendMagic broadcasts the packets on every local network (and to 255.255.255.255 from each), ports 9 and 7, three times.
func sendMagic(macs []net.HardwareAddr) (int, error) {
	targets := broadcastTargets()
	if len(targets) == 0 {
		return 0, errors.New("this machine has no local network to send on")
	}
	return sendTo(macs, targets, []int{9, 7})
}

func sendTo(macs []net.HardwareAddr, targets []target, ports []int) (int, error) {
	used := 0
	for _, t := range targets {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: t.from})
		if err != nil {
			continue
		}
		used++
		for i := 0; i < 3; i++ {
			for _, mac := range macs {
				p := magicPacket(mac)
				for _, port := range ports {
					for _, to := range []net.IP{t.to, net.IPv4bcast} {
						conn.WriteToUDP(p, &net.UDPAddr{IP: to, Port: port})
					}
				}
			}
			if i < 2 {
				time.Sleep(150 * time.Millisecond)
			}
		}
		conn.Close()
	}
	if used == 0 {
		return 0, errors.New("could not send on any local network")
	}
	return used, nil
}
