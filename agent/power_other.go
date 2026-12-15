//go:build !windows

package main

import "errors"

// osPower does nothing off Windows: the agent targets Windows, and other systems only run it for development.
type osPower struct{}

func (osPower) Supported() bool        { return false }
func (osPower) Do(action string) error { return errors.New("not supported on this OS") }
