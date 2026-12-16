//go:build testhooks

package main

import "os"

// testHook reads a setting that only the automated tests use (built with -tags testhooks, never in a release).
func testHook(name string) string { return os.Getenv(name) }
