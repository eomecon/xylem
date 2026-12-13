package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/surrealdb/surrealdb.go/v2/pkg/connection"

	"github.com/eomecon/xylem/internal/core"
)

// boolp is the config-file shape of an explicit enable.
func boolp(v bool) *bool { return &v }

// TestConfigFromCoreDefaultsOn proves the fold from the config file: no enable
// key means on (2.9.0 default) and not explicit; an explicit false stays off and
// explicit; an explicit true stays on and explicit.
func TestConfigFromCoreDefaultsOn(t *testing.T) {
	cases := []struct {
		name         string
		in           core.SurrealDBConfig
		wantEnable   bool
		wantExplicit bool
	}{
		{"absent", core.SurrealDBConfig{}, true, false},
		{"explicit-false", core.SurrealDBConfig{Enable: boolp(false)}, false, true},
		{"explicit-true", core.SurrealDBConfig{Enable: boolp(true)}, true, true},
	}
	for _, c := range cases {
		got := ConfigFromCore(c.in)
		if got.Enable != c.wantEnable || got.EnableExplicit != c.wantExplicit {
			t.Errorf("%s: got enable=%v explicit=%v, want enable=%v explicit=%v",
				c.name, got.Enable, got.EnableExplicit, c.wantEnable, c.wantExplicit)
		}
	}
}

// TestDefaultConfigEnablesProjection pins the documented default: the projection
// is on unless the operator says otherwise.
func TestDefaultConfigEnablesProjection(t *testing.T) {
	d := DefaultConfig()
	if !d.Enable {
		t.Fatal("DefaultConfig().Enable must be true since 2.9.0")
	}
	if d.EnableExplicit {
		t.Fatal("the default is not an explicit request; EnableExplicit must stay false")
	}
}

// surrealdbAuthErr builds the error shape a SurrealDB server returns for a bad
// credential, so the fatal/degrade policy can be tested without a server.
func surrealdbAuthErr() error {
	return &connection.ServerError{
		Code:    -32000,
		Message: "There was a problem with authentication",
		Kind:    connection.KindNotAllowed,
		Details: map[string]any{
			"kind":    "Auth",
			"details": map[string]any{"kind": "InvalidAuth"},
		},
	}
}

// TestAuthFailureFatalOnlyWhenExplicit is the safety point of the default flip:
// with the database on by default a bad credential degrades; with an explicit
// "enable": true it stays fatal.
func TestAuthFailureFatalOnlyWhenExplicit(t *testing.T) {
	authErr := surrealdbAuthErr()
	if !isAuthError(authErr) {
		t.Fatal("test fixture is not recognised as an auth error")
	}

	var warns []string
	warnf := func(format string, args ...any) { warns = append(warns, fmt.Sprintf(format, args...)) }

	// Default-on (the operator never wrote enable): warn once, degrade.
	if err := openFailure(Config{Enable: true, Endpoint: "ws://127.0.0.1:20202"}, authErr, warnf); err != nil {
		t.Fatalf("default-on auth failure must degrade, got fatal: %v", err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "auth failed") {
		t.Fatalf("default-on auth failure should warn exactly once, got %v", warns)
	}

	// Explicit-on: the operator asked for the database; a wrong credential is fatal.
	warns = nil
	err := openFailure(Config{Enable: true, EnableExplicit: true, Endpoint: "ws://127.0.0.1:20202"}, authErr, warnf)
	if err == nil {
		t.Fatal("explicit enable:true with a bad credential must stay fatal")
	}
	if !strings.Contains(err.Error(), "surrealdb auth failed") {
		t.Fatalf("fatal error should name the problem, got %v", err)
	}
	if len(warns) != 0 {
		t.Fatalf("fatal path must not also warn-and-continue, got %v", warns)
	}

	// Unreachable degrades in both modes.
	for _, explicit := range []bool{false, true} {
		warns = nil
		netErr := errors.New("dial tcp 127.0.0.1:1: connect: connection refused")
		if err := openFailure(Config{Enable: true, EnableExplicit: explicit}, netErr, warnf); err != nil {
			t.Fatalf("unreachable (explicit=%v) must degrade, got %v", explicit, err)
		}
		if len(warns) != 1 {
			t.Fatalf("unreachable (explicit=%v) should warn once, got %v", explicit, warns)
		}
	}
}

// TestOpenDefaultConfigDegrades covers the whole default path end to end: the
// zero-value section now means "on", and a closed port produces a nil sink with
// a warning instead of an error.
func TestOpenDefaultConfigDegrades(t *testing.T) {
	var warns []string
	warnf := func(format string, args ...any) { warns = append(warns, fmt.Sprintf(format, args...)) }
	cfg := ConfigFromCore(core.SurrealDBConfig{Endpoint: "ws://127.0.0.1:1"})
	if !cfg.Enable {
		t.Fatal("empty storage.surrealdb must resolve to enabled")
	}
	sink, err := Open(context.Background(), cfg, warnf)
	if err != nil {
		t.Fatalf("unreachable db must degrade, not fail startup: %v", err)
	}
	if sink != nil {
		t.Fatal("unreachable db must yield no sink")
	}
	if len(warns) == 0 {
		t.Fatal("degradation should be logged")
	}
}
