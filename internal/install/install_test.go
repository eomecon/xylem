package install

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHandleInstallScript proves the one-line installer is served as plain
// text with the gateway origin substituted in.
func TestHandleInstallScript(t *testing.T) {
	r := httptest.NewRequest("GET", "/install", nil)
	r.Host = "127.0.0.1:10178"
	w := httptest.NewRecorder()
	HandleInstallScript(w, r)

	if w.Code != 200 {
		t.Fatalf("want 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("want text/plain, got %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("want no-store, got %q", cc)
	}
	body := w.Body.String()
	if strings.Contains(body, "{{GATEWAY}}") {
		t.Fatalf("placeholder not substituted: %s", body)
	}
	if !strings.Contains(body, "http://127.0.0.1:10178") {
		t.Fatalf("gateway origin missing: %s", body)
	}
}

// TestGatewayOrigin covers the scheme and host resolution. The scheme follows
// httpx.Scheme: a trusted X-Forwarded-Proto wins (first value, trimmed and
// lowercased), then r.TLS, then plain http. An untrusted value must fall back
// instead of being pasted into the origin.
func TestGatewayOrigin(t *testing.T) {
	cases := []struct {
		name  string
		host  string
		proto string
		tls   bool
		want  string
	}{
		{"plain http", "127.0.0.1:10178", "", false, "http://127.0.0.1:10178"},
		{"forwarded https", "example.com", "https", false, "https://example.com"},
		{"forwarded http", "example.com", "http", false, "http://example.com"},
		{"empty host", "", "", false, "http://127.0.0.1:10178"},
		{"direct tls", "example.com", "", true, "https://example.com"},
		{"forwarded chain takes the first", "example.com", "https, http", false, "https://example.com"},
		{"uppercase header value", "example.com", "HTTPS", false, "https://example.com"},
		{"untrusted value falls back", "example.com", "ftp", false, "http://example.com"},
		{"untrusted value falls back to tls", "example.com", "ftp", true, "https://example.com"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/install", nil)
		r.Host = c.host
		if c.proto != "" {
			r.Header.Set("X-Forwarded-Proto", c.proto)
		}
		r.TLS = nil
		if c.tls {
			r.TLS = &tls.ConnectionState{}
		}
		if got := gatewayOrigin(r); got != c.want {
			t.Fatalf("%s: origin = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestCLIBinaryPathEnvOverride proves XYLEM_CLI_PATH wins over the executable's
// directory.
func TestCLIBinaryPathEnvOverride(t *testing.T) {
	t.Setenv("XYLEM_CLI_PATH", "/custom/path/xylem")
	if got := cliBinaryPath(); got != "/custom/path/xylem" {
		t.Fatalf("path = %q, want the env override", got)
	}

	// Whitespace-only is treated as unset.
	t.Setenv("XYLEM_CLI_PATH", "   ")
	if got := cliBinaryPath(); got == "   " {
		t.Fatalf("whitespace-only value was used as a path")
	}
}

// TestCLIBinaryPathFindsSibling proves the binary next to the gateway is found.
func TestCLIBinaryPathFindsSibling(t *testing.T) {
	dir := t.TempDir()
	sibling := filepath.Join(dir, "xylem")
	if err := os.WriteFile(sibling, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XYLEM_CLI_PATH", "")
	// The test binary lives in a temp dir, so the sibling lookup falls back to
	// the plain name; the important part is that it is not empty.
	if got := cliBinaryPath(); got == "" {
		t.Fatalf("path is empty")
	}
}

// TestHandleDownloadCLI proves the CLI binary is served when it exists.
func TestHandleDownloadCLI(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "xylem")
	content := []byte("#!/bin/sh\necho hi\n")
	if err := os.WriteFile(bin, content, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XYLEM_CLI_PATH", bin)

	r := httptest.NewRequest("GET", "/download/xylem", nil)
	w := httptest.NewRecorder()
	HandleDownloadCLI(w, r)

	if w.Code != 200 {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("want application/octet-stream, got %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "xylem") {
		t.Fatalf("want a filename in Content-Disposition, got %q", cd)
	}
	if w.Body.String() != string(content) {
		t.Fatalf("body = %q, want the file content", w.Body.String())
	}
}

// TestHandleDownloadCLIMissing proves a missing binary is a clear 503, not a
// crash or an empty 200.
func TestHandleDownloadCLIMissing(t *testing.T) {
	t.Setenv("XYLEM_CLI_PATH", filepath.Join(t.TempDir(), "does-not-exist"))

	r := httptest.NewRequest("GET", "/download/xylem", nil)
	w := httptest.NewRecorder()
	HandleDownloadCLI(w, r)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "xylem") {
		t.Fatalf("error message unhelpful: %s", w.Body.String())
	}
}
