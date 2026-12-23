// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// captureStdout redirects the process stdout for one call. RunSetup prints its
// preview with fmt.Printf rather than the cliOut writer, so the test swaps the
// stdout file handle itself.
func captureStdout(t *testing.T) func() string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	return func() string {
		_ = w.Close()
		os.Stdout = old
		return <-done
	}
}

// setupFixture isolates every path setup writes and returns a fake gateway
// serving one model with a known window.
func setupFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XYLEM_CLIENT_DIR", filepath.Join(home, ".xylem", "tui"))
	t.Setenv("XYLEM_CONFIG_DIR", "")
	t.Setenv("XYLEM_TOKEN", "test-token")
	t.Setenv("XYLEM_API_KEY", "")
	t.Setenv("CLAUDE_SETTINGS", filepath.Join(home, ".claude", "settings.json"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("HERMES_HOME", filepath.Join(home, ".hermes"))
	t.Setenv("OMP_HOME", filepath.Join(home, ".omp"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// A local catalog keeps modelspec.EnsureLocal off the network.
	catalog := filepath.Join(home, "models.json")
	body := `{"p":{"models":{"m":{"id":"m","name":"m","limit":{"context":131072,"output":8192},"modalities":{"input":["text"]}}}}}`
	if err := os.WriteFile(catalog, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XYLEM_MODELS_URL", catalog)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"m","provider":"p","name":"m","context_length":131072}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestSetupCompressAutoUsesProxy(t *testing.T) {
	gw := setupFixture(t)
	setLang(t, "en")
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")

	stop := captureStdout(t)
	code := RunSetup([]string{"--agent", "claude", "--model", "auto", "--gateway", gw, "--compress=auto", "--dry-run"})
	out := stop()
	if code != 0 {
		t.Fatalf("RunSetup = %d, output:\n%s", code, out)
	}
	want := reuse.URL + "/bili/" + gw
	if !strings.Contains(out, want) {
		t.Fatalf("preview missing %q:\n%s", want, out)
	}
}

func TestSetupCompressOffStaysDirect(t *testing.T) {
	gw := setupFixture(t)
	setLang(t, "en")
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")

	stop := captureStdout(t)
	code := RunSetup([]string{"--agent", "claude", "--model", "auto", "--gateway", gw, "--compress=off", "--dry-run"})
	out := stop()
	if code != 0 {
		t.Fatalf("RunSetup = %d, output:\n%s", code, out)
	}
	if strings.Contains(out, "/bili/") {
		t.Fatalf("--compress=off routed through bili:\n%s", out)
	}
	if !strings.Contains(out, "ANTHROPIC_BASE_URL") || !strings.Contains(out, gw) {
		t.Fatalf("preview missing the direct base URL:\n%s", out)
	}
}

// TestSetupCompressDefaultIsOff proves the flag's absence matches --compress=off.
func TestSetupCompressDefaultIsOff(t *testing.T) {
	gw := setupFixture(t)
	setLang(t, "en")
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")

	stop := captureStdout(t)
	code := RunSetup([]string{"--agent", "claude", "--model", "auto", "--gateway", gw, "--dry-run"})
	out := stop()
	if code != 0 {
		t.Fatalf("RunSetup = %d, output:\n%s", code, out)
	}
	if strings.Contains(out, "/bili/") {
		t.Fatalf("default routed through bili:\n%s", out)
	}
}

func TestSetupCompressRejectsUnknownValue(t *testing.T) {
	setupFixture(t)
	stop := captureStdout(t)
	code := RunSetup([]string{"--agent", "claude", "--compress=maybe", "--dry-run"})
	_ = stop()
	if code != 2 {
		t.Fatalf("RunSetup(unknown --compress) = %d, want 2", code)
	}
}

// TestSetupRealWriteKeepsSecret is the counterpart of the preview redaction:
// the actual write must carry the real value, not the *** mask.
func TestSetupRealWriteKeepsSecret(t *testing.T) {
	gw := setupFixture(t)
	home := os.Getenv("HOME")
	setLang(t, "en")
	useOrigins(t, "", "")

	// A real run (no --dry-run) with --yes writes the file. --gateway points at
	// the fixture server: the default loopback port is not listening on a CI
	// runner, and RunSetup reads the model list before it writes anything.
	stop := captureStdout(t)
	code := RunSetup([]string{"--agent", "claude", "--model", "auto", "--gateway", gw, "--token", "real-secret-123456", "--yes"})
	_ = stop()
	if code != 0 {
		t.Fatalf("RunSetup = %d", code)
	}

	settings := filepath.Join(home, ".claude", "settings.json")
	body, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "real-secret-123456") {
		t.Fatalf("written settings lost the real token:\n%s", body)
	}
	if strings.Contains(string(body), `"***"`) {
		t.Fatalf("written settings carries the redaction mask:\n%s", body)
	}
}
