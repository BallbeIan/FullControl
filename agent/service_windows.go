package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

const serviceName = "FullControlAgent"

// serviceConfigDir is the machine-wide config folder used by the service: C:\ProgramData\FullControl. Only
// administrators and SYSTEM can read it (see install), because it holds the token and the certificate's private key.
func serviceConfigDir() string {
	return filepath.Join(knownFolder(windows.FOLDERID_ProgramData, `C:\ProgramData`), "FullControl")
}

type serviceHandler struct{ port int }

// runServiceMode hands control to the Windows service manager. It returns when the service is stopped.
func runServiceMode(args []string) {
	flags := flag.NewFlagSet("service", flag.ContinueOnError)
	port := flags.Int("port", defaultPort, "port to listen on")
	if len(args) > 0 && args[0] == "service" {
		args = args[1:]
	}
	flags.Parse(args)
	if err := svc.Run(serviceName, serviceHandler{port: *port}); err != nil {
		log.Printf("service: %v", err)
	}
}

// Execute is called by the service manager. It starts everything, then waits to be told to stop.
func (h serviceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	stop, err := startService(h.port)
	if err != nil {
		log.Printf("service: could not start: %v", err)
		return false, 1
	}
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for c := range requests {
		switch c.Cmd {
		case svc.Interrogate:
			status <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			status <- svc.Status{State: svc.StopPending}
			stop()
			return false, 0
		}
	}
	return false, 0
}

// startService runs the agent as SYSTEM: the HTTPS server plus the supervisor that keeps the desktop helper alive.
func startService(port int) (stop func(), err error) {
	dir := serviceConfigDir()
	if err := ensureSecureDir(dir); err != nil { // the token and key in it decide who can control this PC
		return nil, err
	}
	setupLogging(dir)
	token, err := loadOrCreateToken(filepath.Join(dir, "token.txt"))
	if err != nil {
		return nil, err
	}
	cert, _, err := loadOrCreateCert(dir)
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	sup, err := newSupervisor(self, dir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	go sup.run(ctx)

	sv := services{
		pw: servicePower{sup: sup}, sh: osShell{}, scr: helperPresence{}, in: helperPresence{},
		screenRoute: sup.proxy(), inputRoute: sup.proxy(), clipRoute: sup.proxy(),
	}
	srv := &http.Server{
		Handler:   newHandler(token, sv, powerDelay),
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
	}
	hardenServer(srv)
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		cancel()
		return nil, fmt.Errorf("cannot listen on port %d: %w", port, err)
	}
	go func() {
		if err := srv.ServeTLS(limitListener(ln, maxConnections, maxPerPeer), "", ""); err != http.ErrServerClosed {
			log.Printf("service: server stopped: %v", err)
		}
	}()
	log.Printf("FullControl agent %s running as a service on port %d", version, port)
	return func() {
		cancel()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		srv.Shutdown(shutdown)
		log.Print("service: stopped")
	}, nil
}
