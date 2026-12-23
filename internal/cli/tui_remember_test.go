// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// isolateHome points HOME and the XDG roots at one temp directory. Every path
// the CLI resolves from a bare home (core.LegacyRoot's ~/.xylem fallback, the
// agent configs, modelspec's table) follows HOME, so redirecting only the
// xylem overrides still lets a real file on this machine leak into a test: a
// client file in ~/.xylem is read when the isolated client root has none, and
// ServerDir() falls back to ~/.xylem for anything the test does not override.
// A test that asserts an empty/default value needs all of them isolated.
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	return home
}

func isolateTUIConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	isolateHome(t)
	t.Setenv("XYLEM_CONFIG_DIR", dir)
	t.Setenv("XYLEM_HOME", dir)
	t.Setenv("XYLEM_GATEWAY_URL", "")
	return dir
}

func readTUIGatewayFile(t *testing.T) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(TUIGatewayPath())
	if err != nil {
		if os.IsNotExist(err) {
			return "", false
		}
		t.Fatal(err)
	}
	return string(b), true
}

func assertNoConfigOrCredentials(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"config.json", "credentials.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s was written", name)
		}
	}
}

func TestResolveTUIGatewayRemembered(t *testing.T) {
	dir := isolateTUIConfig(t)

	got, err := ResolveTUIGateway("http://10.1.0.1:10178/", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://10.1.0.1:10178" {
		t.Fatalf("first write = %q", got)
	}
	body, ok := readTUIGatewayFile(t)
	if !ok || body != "http://10.1.0.1:10178\n" {
		t.Fatalf("file = %q ok=%v", body, ok)
	}
	st, err := os.Stat(TUIGatewayPath())
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 600", perm)
	}
	assertNoConfigOrCredentials(t, dir)

	// host:10178 and http://host:10178 are the same stored address.
	same, err := ResolveTUIGateway("10.1.0.1:10178", true)
	if err != nil {
		t.Fatal(err)
	}
	if same != "http://10.1.0.1:10178" {
		t.Fatalf("normalized = %q", same)
	}

	t.Setenv("XYLEM_GATEWAY_URL", "http://from-env:9000")
	second, err := ResolveTUIGateway("http://from-env:9000", false)
	if err != nil {
		t.Fatal(err)
	}
	if second != "http://10.1.0.1:10178" {
		t.Fatalf("read without flag = %q, want remembered", second)
	}

	third, err := ResolveTUIGateway("https://other.example:9443", true)
	if err != nil {
		t.Fatal(err)
	}
	if third != "https://other.example:9443" {
		t.Fatalf("overwrite = %q", third)
	}
	again, err := ResolveTUIGateway("", false)
	if err != nil {
		t.Fatal(err)
	}
	if again != "https://other.example:9443" {
		t.Fatalf("after overwrite = %q", again)
	}
	assertNoConfigOrCredentials(t, dir)
}

func TestResolveTUIGatewayRejectsIllegal(t *testing.T) {
	dir := isolateTUIConfig(t)
	if _, err := ResolveTUIGateway("http://kept.example:10178", true); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "   ", "ftp://h:1", "file:///tmp/x"} {
		if _, err := ResolveTUIGateway(raw, true); err == nil {
			t.Fatalf("accepted %q", raw)
		}
		body, ok := readTUIGatewayFile(t)
		if !ok || body != "http://kept.example:10178\n" {
			t.Fatalf("after %q file = %q ok=%v", raw, body, ok)
		}
	}
	assertNoConfigOrCredentials(t, dir)
}

// TestResolveTUIGatewayUnwritableConfigWarns proves a config directory that
// cannot be written (another owner, read-only mount, container) only produces
// a warning: the address is still returned, the error is nil and the TUI can
// open.
func TestResolveTUIGatewayUnwritableConfigWarns(t *testing.T) {
	dir := isolateTUIConfig(t)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) }) // before TempDir removes it

	var buf strings.Builder
	orig := tuiWarnOut
	tuiWarnOut = &buf
	t.Cleanup(func() { tuiWarnOut = orig })

	got, err := ResolveTUIGateway("https://xylem.local.haochang.me", true)
	if err != nil {
		t.Fatalf("unwritable config dir failed the run: %v", err)
	}
	if got != "https://xylem.local.haochang.me" {
		t.Fatalf("address = %q", got)
	}
	warn := buf.String()
	if warn == "" {
		t.Fatal("no warning printed")
	}
	if !strings.Contains(warn, "https://xylem.local.haochang.me") {
		t.Fatalf("warning does not name the address: %q", warn)
	}
	if _, ok := readTUIGatewayFile(t); ok {
		t.Fatal("file was written into a read-only config dir")
	}
	// An invalid address is still a hard error, warning or not.
	if _, err := ResolveTUIGateway("ftp://no.example", true); err == nil {
		t.Fatal("invalid address accepted")
	}
	assertNoConfigOrCredentials(t, dir)
}

// TestTUIGatewayEnterUnwritableConfigStillConnects proves the address box
// follows the same rule as --gateway: an unwritable config directory only
// warns, and the typed address still connects.
func TestTUIGatewayEnterUnwritableConfigStillConnects(t *testing.T) {
	dir := isolateTUIConfig(t)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) }) // before TempDir removes it

	var buf strings.Builder
	orig := tuiWarnOut
	tuiWarnOut = &buf
	t.Cleanup(func() { tuiWarnOut = orig })

	m := gatewayField(t)
	m.gwBuf = "typed.example:10178/"
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter did not start a connection")
	}
	got := next.(*tui)
	if got.err != nil {
		t.Fatalf("save failure stopped the connection: %v", got.err)
	}
	if got.st != stLoading {
		t.Fatalf("stage = %v", got.st)
	}
	if got.gw.BaseURL != "http://typed.example:10178" {
		t.Fatalf("base = %q", got.gw.BaseURL)
	}
	warn := buf.String()
	if warn == "" || !strings.Contains(warn, "http://typed.example:10178") {
		t.Fatalf("warning = %q", warn)
	}
	if _, ok := readTUIGatewayFile(t); ok {
		t.Fatal("file was written into a read-only config dir")
	}

	// An invalid address still stops at the box, and says nothing.
	buf.Reset()
	invalid := gatewayField(t)
	invalid.gwBuf = "ftp://no.example"
	next, cmd = invalid.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	bad := next.(*tui)
	if cmd != nil || bad.err == nil || bad.st != stGateway {
		t.Fatalf("invalid address: stage=%v err=%v cmd=%v", bad.st, bad.err, cmd != nil)
	}
	if buf.Len() != 0 {
		t.Fatalf("invalid address warned: %q", buf.String())
	}
}

func TestResolveTUIGatewayDefaultNotWritten(t *testing.T) {
	dir := isolateTUIConfig(t)
	got, err := ResolveTUIGateway("http://ignored.example:1", false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://127.0.0.1:10178" {
		t.Fatalf("default = %q", got)
	}
	if _, ok := readTUIGatewayFile(t); ok {
		t.Fatal("default was written")
	}

	t.Setenv("XYLEM_GATEWAY_URL", "http://from-env:9000")
	got, err = ResolveTUIGateway("", false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://from-env:9000" {
		t.Fatalf("env = %q", got)
	}
	if _, ok := readTUIGatewayFile(t); ok {
		t.Fatal("env address was written")
	}

	// An explicit --gateway of the loopback address is the user's choice.
	got, err = ResolveTUIGateway("http://127.0.0.1:10178", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://127.0.0.1:10178" {
		t.Fatalf("explicit default = %q", got)
	}
	body, ok := readTUIGatewayFile(t)
	if !ok || body != "http://127.0.0.1:10178\n" {
		t.Fatalf("explicit file = %q ok=%v", body, ok)
	}
	assertNoConfigOrCredentials(t, dir)
}

func TestResolveTUIGatewayEnvDoesNotOverrideRemembered(t *testing.T) {
	isolateTUIConfig(t)
	if _, err := ResolveTUIGateway("http://saved.example:10178", true); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XYLEM_GATEWAY_URL", "http://from-env:9000")
	got, err := ResolveTUIGateway("http://from-env:9000", false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://saved.example:10178" {
		t.Fatalf("got %q, env replaced the remembered address", got)
	}
}

func gatewayField(t *testing.T) *tui {
	t.Helper()
	m := newTUI(NewGateway("http://127.0.0.1:1", ""), "", "")
	m.st = stGateway
	return m
}

func TestGatewayPasteInsertsWithoutSubmit(t *testing.T) {
	m := gatewayField(t)
	next, cmd := m.Update(tea.PasteMsg{Content: "http://10.0.0.8:10178"})
	got := next.(*tui)
	if got.gwBuf != "http://10.0.0.8:10178" {
		t.Fatalf("gwBuf = %q", got.gwBuf)
	}
	if got.st != stGateway {
		t.Fatalf("stage = %v, paste submitted", got.st)
	}
	if cmd != nil {
		t.Fatal("paste returned a command")
	}
	view := got.View()
	if !strings.Contains(view.Content, "gateway:") || !strings.Contains(view.Content, "http://10.0.0.8:10178") {
		t.Fatalf("gateway line missing paste:\n%s", view.Content)
	}

	// Typing and backspace still edit the same buffer.
	next, _ = got.Update(tea.KeyPressMsg{Text: "x", Code: 'x'})
	got = next.(*tui)
	if got.gwBuf != "http://10.0.0.8:10178x" {
		t.Fatalf("after type = %q", got.gwBuf)
	}
	next, _ = got.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	got = next.(*tui)
	if got.gwBuf != "http://10.0.0.8:10178" || got.st != stGateway {
		t.Fatalf("after backspace buf=%q stage=%v", got.gwBuf, got.st)
	}
}

func TestGatewayPasteStripsNewlines(t *testing.T) {
	m := gatewayField(t)
	m.gwBuf = "http://"
	next, cmd := m.Update(tea.PasteMsg{Content: "10.2.0.3\r\n:10178\n\x00\x1b"})
	got := next.(*tui)
	if got.gwBuf != "http://10.2.0.3:10178" {
		t.Fatalf("gwBuf = %q", got.gwBuf)
	}
	if got.st != stGateway || cmd != nil {
		t.Fatalf("newline paste submitted: stage=%v cmd=%v", got.st, cmd != nil)
	}
	view := got.View()
	if !strings.Contains(view.Content, "gateway:") || !strings.Contains(view.Content, "http://10.2.0.3:10178") {
		t.Fatalf("gateway line missing stripped paste:\n%s", view.Content)
	}

	next, cmd = got.Update(tea.PasteMsg{Content: "\r\n\n"})
	got = next.(*tui)
	if got.gwBuf != "http://10.2.0.3:10178" || got.st != stGateway || cmd != nil {
		t.Fatalf("blank paste changed buf=%q stage=%v cmd=%v", got.gwBuf, got.st, cmd != nil)
	}
}

func TestGatewayPasteDoesNotTouchKeyField(t *testing.T) {
	m := newTUI(NewGateway("http://127.0.0.1:1", ""), "", "")
	m.st = stNeedKey
	m.keyBuf = "secret"
	next, cmd := m.Update(tea.PasteMsg{Content: "http://10.0.0.8:10178\n"})
	got := next.(*tui)
	if got.keyBuf != "secret" || got.gwBuf != "" || got.st != stNeedKey || cmd != nil {
		t.Fatalf("key field changed: key=%q gw=%q stage=%v", got.keyBuf, got.gwBuf, got.st)
	}
}

func TestTUIGatewayEnterRemembersValid(t *testing.T) {
	isolateTUIConfig(t)
	m := gatewayField(t)
	m.gwBuf = "  typed.example:10178/  "
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter did not start a connection")
	}
	got := next.(*tui)
	if got.st != stLoading {
		t.Fatalf("stage = %v", got.st)
	}
	if got.gw.BaseURL != "http://typed.example:10178" {
		t.Fatalf("base = %q", got.gw.BaseURL)
	}
	body, ok := readTUIGatewayFile(t)
	if !ok || body != "http://typed.example:10178\n" {
		t.Fatalf("file = %q ok=%v", body, ok)
	}
	// Do not run cmd: that would dial.
}

func TestTUIGatewayEnterInvalidDoesNotWrite(t *testing.T) {
	isolateTUIConfig(t)
	if _, err := ResolveTUIGateway("http://kept.example:10178", true); err != nil {
		t.Fatal(err)
	}
	m := gatewayField(t)
	m.gwBuf = "ftp://no.example"
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := next.(*tui)
	if cmd != nil || got.st != stGateway {
		t.Fatalf("invalid enter submitted: stage=%v cmd=%v", got.st, cmd != nil)
	}
	body, ok := readTUIGatewayFile(t)
	if !ok || body != "http://kept.example:10178\n" {
		t.Fatalf("file = %q ok=%v", body, ok)
	}
}

func TestTUIGatewayEnterEmptyDoesNotWriteDefault(t *testing.T) {
	isolateTUIConfig(t)
	if _, err := ResolveTUIGateway("http://kept.example:10178", true); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XYLEM_GATEWAY_URL", "")
	m := gatewayField(t)
	m.gwBuf = "   "
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("empty enter did not connect")
	}
	got := next.(*tui)
	if got.gw.BaseURL != "http://127.0.0.1:10178" {
		t.Fatalf("base = %q", got.gw.BaseURL)
	}
	body, ok := readTUIGatewayFile(t)
	if !ok || body != "http://kept.example:10178\n" {
		t.Fatalf("empty enter changed file to %q ok=%v", body, ok)
	}
}

func TestTUIGatewayConnectFailureKeepsRemembered(t *testing.T) {
	isolateTUIConfig(t)
	if _, err := ResolveTUIGateway("http://old.example:10178", true); err != nil {
		t.Fatal(err)
	}
	m := gatewayField(t)
	m.st = stLoading
	next, _ := m.Update(loadedMsg{err: &ConnectError{BaseURL: m.gw.BaseURL, Err: errors.New("refused")}})
	got := next.(*tui)
	if got.st != stGateway {
		t.Fatalf("stage = %v", got.st)
	}
	body, ok := readTUIGatewayFile(t)
	if !ok || body != "http://old.example:10178\n" {
		t.Fatalf("failure erased file: %q ok=%v", body, ok)
	}

	got.gwBuf = "http://new.example:10178"
	next, cmd := got.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("confirm did not connect")
	}
	confirmed := next.(*tui)
	_, _ = confirmed.Update(loadedMsg{err: &ConnectError{BaseURL: confirmed.gw.BaseURL, Err: errors.New("refused")}})
	body, ok = readTUIGatewayFile(t)
	if !ok || body != "http://new.example:10178\n" {
		t.Fatalf("new address not kept after failure: %q ok=%v", body, ok)
	}
}
