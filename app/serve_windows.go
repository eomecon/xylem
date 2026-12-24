//go:build windows

package main

// watchReload is a no-op on Windows: there is no SIGHUP.
func watchReload() {}
