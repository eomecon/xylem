// SPDX-License-Identifier: MIT
// AI-Generated: true

package core

import (
	"os"
	"path/filepath"
	"strings"
)

// The CLI writes two kinds of files, owned by two different parties, so they
// live in two roots:
//
//	client root (~/.xylem/tui, 0700, owned by the person running the CLI):
//	  credentials.json, tui-gateway, agent.yaml, models.json
//	server root (from the deployment manifest, e.g. /data/xylem/prod, owned by
//	HOST_UID): config.json, stats.jsonl, cooldown.json, auth_tokens.json
//
// Before this split everything sat in one directory. Reads therefore fall back
// to the old root, writes never do: a read-only legacy checkout must not be
// able to pull new writes back into the shared directory.

const (
	// ClientDirEnv overrides the client root.
	ClientDirEnv = "XYLEM_CLIENT_DIR"
	// ServerDirEnv overrides the server root; deploy/env/*.env carries it as
	// XYLEM_HOME, which is the fallback below.
	ServerDirEnv = "XYLEM_SERVER_DIR"
	// legacyConfigDirEnv was the pre-split override for everything. It still
	// works for the client root so existing shells and tests keep resolving the
	// same files, but it no longer moves server state.
	legacyConfigDirEnv = "XYLEM_CONFIG_DIR"
)

// legacyRootName is the directory that used to hold both roots.
const legacyRootName = ".xylem"

// ClientFileNames are the files that belong to the person running the CLI.
var ClientFileNames = []string{"credentials.json", "tui-gateway", "agent.yaml", "models.json"}

// ServerFileNames are the files the gateway owns.
var ServerFileNames = []string{"config.json", "stats.jsonl", "cooldown.json", "auth_tokens.json"}

func homeDir() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return "", false
	}
	return home, true
}

// LegacyRoot is the old single directory (~/.xylem).
func LegacyRoot() string {
	if home, ok := homeDir(); ok {
		return filepath.Join(home, legacyRootName)
	}
	return legacyRootName
}

// ClientDir resolves the per-user client root in this order:
// XYLEM_CLIENT_DIR, XYLEM_CONFIG_DIR (pre-split override), ~/.xylem/tui.
func ClientDir() string {
	if d := strings.TrimSpace(os.Getenv(ClientDirEnv)); d != "" {
		return d
	}
	if d := strings.TrimSpace(os.Getenv(legacyConfigDirEnv)); d != "" {
		return d
	}
	if home, ok := homeDir(); ok {
		return filepath.Join(home, legacyRootName, "tui")
	}
	return filepath.Join(legacyRootName, "tui")
}

// ServerDir resolves the gateway's data root in this order:
// XYLEM_SERVER_DIR, XYLEM_HOME (the manifest value), ~/.xylem (legacy).
//
// The legacy fallback keeps a checkout without a manifest usable, but the
// deployment never relies on it: deploy/env/*.env always sets XYLEM_HOME.
func ServerDir() string {
	if d := strings.TrimSpace(os.Getenv(ServerDirEnv)); d != "" {
		return d
	}
	if d := strings.TrimSpace(os.Getenv("XYLEM_HOME")); d != "" {
		return d
	}
	return LegacyRoot()
}

// ClientPath is ClientDir()/name.
func ClientPath(name string) string { return filepath.Join(ClientDir(), name) }

// ServerPath is ServerDir()/name.
func ServerPath(name string) string { return filepath.Join(ServerDir(), name) }

// ReadClientFile reads a client file from the client root and, when it is not
// there, from the legacy root (read-only compatibility). It returns the path it
// actually read so callers can tell the user where the data still is.
func ReadClientFile(name string) ([]byte, string, error) {
	p := ClientPath(name)
	if data, err := os.ReadFile(p); err == nil {
		return data, p, nil
	} else if !os.IsNotExist(err) {
		return nil, p, err
	}
	legacy := filepath.Join(LegacyRoot(), name)
	if legacy == p {
		return nil, p, os.ErrNotExist
	}
	data, err := os.ReadFile(legacy)
	if err != nil {
		return nil, p, err
	}
	return data, legacy, nil
}

// LegacyClientPath is where a client file sat before the split, when that
// location is actually different from the current one.
func LegacyClientPath(name string) (string, bool) {
	legacy := filepath.Join(LegacyRoot(), name)
	if legacy == ClientPath(name) {
		return "", false
	}
	return legacy, true
}
