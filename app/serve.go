package main

import (
	"fmt"
	"net/http"
	"os"

	"github.com/eomecon/xylem/internal/core"
)

// warnf is the gateway's startup/runtime warning sink: warnings go to stderr
// and never abort the process.
func warnf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[xylem] "+format+"\n", args...)
}

// serveApp mounts the generated route table (app/routes_gen.go) and listens.
//
// Routes live in routes/routes.json and are turned into mount(mux) by
// `make gen`; this file only owns the server lifecycle.
func serveApp(addr string) error {
	// The loop breaker keeps a process-lifetime cleanup goroutine; stop it on
	// the one orderly exit this server has (ListenAndServe returning).
	defer core.StopBreaker()
	// Device tokens are a file in the config directory. A missing file is a
	// fresh install; a read error must not keep the gateway from starting.
	if err := core.AttachDeviceTokenFile(); err != nil {
		warnf("device tokens will not survive a restart: %v", err)
	}

	mux := http.NewServeMux()
	mount(mux)
	return http.ListenAndServe(addr, mux)
}
