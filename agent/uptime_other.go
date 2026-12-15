//go:build !windows

package main

// uptimeSeconds is only implemented on Windows (the agent's target); -1 means unknown.
func uptimeSeconds() int64 { return -1 }
