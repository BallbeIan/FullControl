//go:build !testhooks

package main

// testHook reads a setting that only the automated tests use. Release builds have none: a program that runs with administrator
// rights must not let the environment it was started from change where it downloads installers from or where it writes files.
func testHook(name string) string { return "" }
