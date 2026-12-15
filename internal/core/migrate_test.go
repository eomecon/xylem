// SPDX-License-Identifier: MIT
// AI-Generated: true

package core

import (
	"os"
	"path/filepath"
	"testing"
)

// isolate points HOME at a temp dir and sets both roots explicitly.
func isolate(t *testing.T) (home, client, server string) {
	t.Helper()
	home = t.TempDir()
	client = filepath.Join(home, "client")
	server = filepath.Join(home, "server")
	t.Setenv("HOME", home)
	t.Setenv("XYLEM_CLIENT_DIR", client)
	t.Setenv("XYLEM_SERVER_DIR", server)
	t.Setenv("XYLEM_HOME", "")
	t.Setenv("XYLEM_CONFIG_DIR", "")
	return home, client, server
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestSplitRoots proves the two roots resolve independently and that the old
// catch-all override (XYLEM_CONFIG_DIR) only moves the client root now.
func TestSplitRoots(t *testing.T) {
	home, client, server := isolate(t)
	if got := ClientDir(); got != client {
		t.Fatalf("ClientDir = %s, want %s", got, client)
	}
	if got := ServerDir(); got != server {
		t.Fatalf("ServerDir = %s, want %s", got, server)
	}

	// XYLEM_CONFIG_DIR is the pre-split override: client only.
	t.Setenv("XYLEM_SERVER_DIR", "")
	t.Setenv("XYLEM_CLIENT_DIR", "")
	t.Setenv("XYLEM_CONFIG_DIR", "/tmp/legacy-override")
	if got := ClientDir(); got != "/tmp/legacy-override" {
		t.Fatalf("ClientDir with XYLEM_CONFIG_DIR = %s", got)
	}
	if got := ServerDir(); got != LegacyRoot() {
		t.Fatalf("ServerDir must not follow XYLEM_CONFIG_DIR, got %s", got)
	}

	// The client default is a subdirectory of the old root, not the root.
	t.Setenv("XYLEM_CONFIG_DIR", "")
	if got := ClientDir(); got != filepath.Join(home, ".xylem", "tui") {
		t.Fatalf("ClientDir default = %s", got)
	}
}

// TestPlanAndApplyMigration covers move, no-overwrite and leftovers, and shows
// a second run changes nothing.
func TestPlanAndApplyMigration(t *testing.T) {
	home, client, server := isolate(t)
	legacy := filepath.Join(home, ".xylem")

	write(t, filepath.Join(legacy, "credentials.json"), `{"token":"t"}`)
	write(t, filepath.Join(legacy, "agent.yaml"), "gateway: http://127.0.0.1:10178\n")
	write(t, filepath.Join(legacy, "stats.jsonl"), "{}\n")
	write(t, filepath.Join(legacy, "config.json"), `{"legacy":true}`)
	write(t, filepath.Join(legacy, "trajectory.jsonl"), "{}\n")
	write(t, filepath.Join(legacy, "config.json.bak-20261101"), "{}")
	// A server file already in the new root: migration must not overwrite it.
	write(t, filepath.Join(server, "config.json"), `{"new":true}`)

	plan, err := PlanMigration()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]MigrateEntry{}
	for _, e := range plan.Entries {
		byName[e.Name] = e
	}
	checks := map[string]MigrateAction{
		"credentials.json":         MigrateMove,
		"agent.yaml":               MigrateMove,
		"stats.jsonl":              MigrateMove,
		"config.json":              MigrateConflict,
		"trajectory.jsonl":         MigrateLeftover,
		"config.json.bak-20261101": MigrateLeftover,
	}
	for name, want := range checks {
		if got := byName[name].Action; got != want {
			t.Fatalf("%s action = %v, want %v", name, got, want)
		}
	}

	moved, err := ApplyMigration(plan)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 3 {
		t.Fatalf("moved = %d, want 3", moved)
	}
	for _, p := range []string{
		filepath.Join(client, "credentials.json"),
		filepath.Join(client, "agent.yaml"),
		filepath.Join(server, "stats.jsonl"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("target missing: %s", p)
		}
	}
	// The pre-existing server config was not overwritten, and its legacy twin
	// stayed where it was for a human to compare.
	if b, _ := os.ReadFile(filepath.Join(server, "config.json")); string(b) != `{"new":true}` {
		t.Fatalf("server config overwritten: %s", b)
	}
	if _, err := os.Stat(filepath.Join(legacy, "config.json")); err != nil {
		t.Fatalf("conflicting source was moved: %v", err)
	}
	// Leftovers stay put.
	for _, name := range []string{"trajectory.jsonl", "config.json.bak-20261101"} {
		if _, err := os.Stat(filepath.Join(legacy, name)); err != nil {
			t.Fatalf("leftover %s was touched: %v", name, err)
		}
	}
	// Sources of moved files are gone.
	for _, name := range []string{"credentials.json", "agent.yaml", "stats.jsonl"} {
		if _, err := os.Stat(filepath.Join(legacy, name)); !os.IsNotExist(err) {
			t.Fatalf("source %s still present (err=%v)", name, err)
		}
	}

	// Idempotent: nothing left to move, and a second apply writes nothing.
	again, err := PlanMigration()
	if err != nil {
		t.Fatal(err)
	}
	if n := again.Counts()[MigrateMove]; n != 0 {
		t.Fatalf("second plan has %d moves, want 0", n)
	}
	if moved2, err := ApplyMigration(again); err != nil || moved2 != 0 {
		t.Fatalf("second apply moved=%d err=%v", moved2, err)
	}
}

// TestMigrateRefusesLegacyServerRoot keeps the deployment honest: with no
// manifest the server root is the old directory, so there is nothing to sort
// into and the command must say so instead of half-migrating.
func TestMigrateRefusesLegacyServerRoot(t *testing.T) {
	home, _, _ := isolate(t)
	t.Setenv("XYLEM_SERVER_DIR", "")
	t.Setenv("XYLEM_HOME", "")
	write(t, filepath.Join(home, ".xylem", "config.json"), "{}")

	if _, err := PlanMigration(); err != ErrServerIsLegacy {
		t.Fatalf("err = %v, want ErrServerIsLegacy", err)
	}
}
