package main

import (
	"fmt"
	"log"
	"path/filepath"

	"golang.org/x/sys/windows/svc/mgr"
)

// rotateToken replaces the pairing token with a new one and restarts the service, which ends every session that used the old
// token at once. Use it when someone else may have seen the QR code (a photo, a screenshot, a shared screen): until the token is
// replaced, whoever has it can control this PC. Every phone has to scan the new code. The certificate stays.
func rotateToken() error {
	if ok, err := needAdmin("rotate-token"); !ok {
		return err
	}
	dir := serviceConfigDir()
	if err := ensureSecureDir(dir); err != nil {
		return err
	}
	token, err := newToken()
	if err != nil {
		return err
	}
	if err := writeToken(filepath.Join(dir, "token.txt"), token); err != nil {
		return fmt.Errorf("could not save the new token: %w", err)
	}
	log.Print("the pairing token was replaced")
	installed, _ := serviceState()
	if !installed {
		return nil
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer service.Close()
	if !stopAndWait(service) {
		return fmt.Errorf("the new token is saved, but the service did not stop in time, so the old token keeps working until it restarts: restart the %q service", serviceName)
	}
	if err := service.Start(); err != nil {
		return fmt.Errorf("the new token is saved, but the service did not start again: %w", err)
	}
	return nil
}
