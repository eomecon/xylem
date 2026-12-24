//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// watchReload re-reads config.json when the process receives SIGHUP.
// `xylem gateway reload` sends that signal to the recorded pid; a foreground
// `xylem serve` can be reloaded the same way.
func watchReload() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	go func() {
		for range ch {
			reloadLiveConfig()
		}
	}()
}
