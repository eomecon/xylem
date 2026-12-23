// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eomecon/xylem/internal/i18n"
)

// isolateBiliHome points every path this slice writes at a temp directory and
// simulates a machine with node and bili installed. It returns the temp root.
func isolateBiliHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, ".config"))
	// The window resolver reads the synced model table; point it at an empty
	// directory so no test picks up the machine's own copy by accident.
	t.Setenv("XYLEM_CLIENT_DIR", filepath.Join(root, "client"))
	t.Setenv("PATH", "/usr/bin:/bin")

	oldLook := lookPathFn
	t.Cleanup(func() { lookPathFn = oldLook })
	lookPathFn = func(name string) (string, error) {
		switch name {
		case "bili":
			return filepath.Join(root, "bin", "bili"), nil
		case "node":
			return filepath.Join(root, "bin", "node"), nil
		}
		return oldLook(name)
	}
	return root
}

// captureOut swaps cliOut for the duration of one call.
func captureOut(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := cliOut
	cliOut = &buf
	t.Cleanup(func() { cliOut = old })
	return &buf
}

// recordCmds replaces runCmdFn with a recorder. The returned slice grows with
// every command, joined as "name arg arg" for easy substring assertions.
func recordCmds(t *testing.T) *[]string {
	t.Helper()
	var got []string
	old := runCmdFn
	t.Cleanup(func() { runCmdFn = old })
	runCmdFn = func(name string, args ...string) (string, error) {
		got = append(got, strings.Join(append([]string{name}, args...), " "))
		return "", nil
	}
	return &got
}

// setLang pins the output language for one test and restores it afterwards.
func setLang(t *testing.T, lang string) {
	t.Helper()
	old := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(old) })
	i18n.SetLang(lang)
}

// TestBiliDeployDryRunWritesNothing proves --dry-run is inert: no config file,
// no unit, and not a single service-manager call.
func TestBiliDeployDryRunWritesNothing(t *testing.T) {
	root := isolateBiliHome(t)
	useOrigins(t, "", "") // nothing listening: the deploy path is reached
	setLang(t, "en")
	cmds := recordCmds(t)
	out := captureOut(t)

	if err := deployBili(BiliDeployOptions{DryRun: true}); err != nil {
		t.Fatalf("deployBili(dry-run) = %v", err)
	}
	if len(*cmds) != 0 {
		t.Fatalf("dry-run ran commands: %v", *cmds)
	}
	if _, err := os.Stat(BiliConfigPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run created %s: err=%v", BiliConfigPath(), err)
	}
	if _, err := os.Stat(filepath.Join(root, ".config", "billion-context")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run created the config directory")
	}

	text := out.String()
	for _, want := range []string{"port 18790", "xylem-bili", BiliConfigPath()} {
		if !strings.Contains(text, want) {
			t.Fatalf("dry-run output missing %q:\n%s", want, text)
		}
	}
	// The preview has to carry the real platform body, not a placeholder: on
	// Linux the unit is what gets enabled, on macOS the plist is what launchd
	// bootstraps. Windows only prints a manual hint.
	switch runtime.GOOS {
	case "linux":
		for _, want := range []string{"[Service]", "ExecStart=", "start -c xylem", "Restart=always", "WantedBy=default.target"} {
			if !strings.Contains(text, want) {
				t.Fatalf("unit preview missing %q:\n%s", want, text)
			}
		}
	case "darwin":
		for _, want := range []string{"com.xylem.bili", "<key>RunAtLoad</key>", "start"} {
			if !strings.Contains(text, want) {
				t.Fatalf("plist preview missing %q:\n%s", want, text)
			}
		}
	}
}

// TestEnsureBiliConfigKeepsCustomKeysAndAddsSessions proves a redeploy leaves
// every hand-tuned key alone while adding sessions.dir: a config written before
// the session split shares the 8787 store, and bili then logs a foreign writer.
func TestEnsureBiliConfigKeepsCustomKeysAndAddsSessions(t *testing.T) {
	isolateBiliHome(t)
	path := BiliConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	custom := "{\n  \"port\": 18790,\n  \"compress\": {\"nudgeGrowthTokens\": 50000}\n}\n"
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}

	got, created, sessionsAdded, err := ensureBiliConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got != path {
		t.Fatalf("path = %q, want %q", got, path)
	}
	if created {
		t.Fatalf("created = true for an existing file")
	}
	if !sessionsAdded {
		t.Fatalf("sessionsAdded = false for a config without sessions.dir")
	}
	doc := readJSON(t, path)
	if doc["port"] != float64(18790) {
		t.Fatalf("port changed: %v", doc["port"])
	}
	compress, _ := doc["compress"].(map[string]any)
	if compress["nudgeGrowthTokens"] != float64(50000) {
		t.Fatalf("custom compress block lost: %#v", compress)
	}
	sessions, _ := doc["sessions"].(map[string]any)
	if sessions["dir"] != BiliSessionsDir() {
		t.Fatalf("sessions.dir = %v, want %q", sessions["dir"], BiliSessionsDir())
	}

	// A second redeploy is a no-op: the key is already there.
	_, _, sessionsAdded, err = ensureBiliConfig()
	if err != nil {
		t.Fatal(err)
	}
	if sessionsAdded {
		t.Fatal("sessions.dir added twice")
	}
}

// TestEnsureBiliConfigKeepsCustomSessionsDir proves a directory the user chose
// on purpose is never overwritten by the default.
func TestEnsureBiliConfigKeepsCustomSessionsDir(t *testing.T) {
	isolateBiliHome(t)
	path := BiliConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	customDir := filepath.Join(t.TempDir(), "elsewhere")
	custom := "{\n  \"port\": 18790,\n  \"sessions\": {\"dir\": " + strconv.Quote(customDir) + "}\n}\n"
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, sessionsAdded, err := ensureBiliConfig()
	if err != nil {
		t.Fatal(err)
	}
	if sessionsAdded {
		t.Fatal("a configured sessions.dir was overwritten")
	}
	sessions, _ := readJSON(t, path)["sessions"].(map[string]any)
	if sessions["dir"] != customDir {
		t.Fatalf("sessions.dir = %v, want %q", sessions["dir"], customDir)
	}
}

// TestEnsureBiliConfigCreates proves a missing config is written with the
// fixed body and owner-only permissions.
func TestEnsureBiliConfigCreates(t *testing.T) {
	isolateBiliHome(t)

	path, created, _, err := ensureBiliConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatalf("created = false for a missing file")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != biliOwnConfigBody() {
		t.Fatalf("body = %q", body)
	}
	if !strings.Contains(string(body), `"port": 18790`) {
		t.Fatalf("body does not pin port 18790:\n%s", body)
	}
	// The owned instance must not share the 8787 daemon's session store: bili
	// itself warns about two processes walking the same session alarms.
	doc := readJSON(t, path)
	sessions, _ := doc["sessions"].(map[string]any)
	if sessions["dir"] != BiliSessionsDir() {
		t.Fatalf("sessions.dir = %v, want %q", sessions["dir"], BiliSessionsDir())
	}
	if !strings.HasSuffix(BiliSessionsDir(), filepath.Join("billion-context", "sessions-xylem")) {
		t.Fatalf("sessions dir is not the dedicated one: %q", BiliSessionsDir())
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 600", perm)
	}
}

// TestBiliDeployReusesSharedInstance proves a live 8787 short-circuits deploy:
// exit 0 semantics, no config, no unit, no command.
func TestBiliDeployReusesSharedInstance(t *testing.T) {
	isolateBiliHome(t)
	setLang(t, "en")
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")
	cmds := recordCmds(t)
	out := captureOut(t)

	if err := deployBili(BiliDeployOptions{}); err != nil {
		t.Fatalf("deployBili = %v", err)
	}
	if len(*cmds) != 0 {
		t.Fatalf("reuse ran commands: %v", *cmds)
	}
	if _, err := os.Stat(BiliConfigPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reuse wrote the config: %v", err)
	}
	if _, err := os.Stat(biliServiceUnitPath()); err == nil && biliServiceUnitPath() != "" {
		t.Fatalf("reuse wrote a unit file")
	}
	if !strings.Contains(out.String(), "reusing") {
		t.Fatalf("reuse message missing:\n%s", out.String())
	}
}

// TestBiliDeployWithoutRuntime proves the missing-runtime path writes nothing
// and returns the Slice 1 hint.
func TestBiliDeployWithoutRuntime(t *testing.T) {
	isolateBiliHome(t)
	useOrigins(t, "", "")
	cmds := recordCmds(t)
	out := captureOut(t)

	oldLook := lookPathFn
	lookPathFn = func(string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { lookPathFn = oldLook })

	setLang(t, "zh")
	err := deployBili(BiliDeployOptions{})
	if err == nil {
		t.Fatalf("deployBili = nil without bili/node")
	}
	if !strings.Contains(err.Error(), biliHintNoBili) && !strings.Contains(err.Error(), biliHintNoNode) {
		t.Fatalf("error %q does not carry the install hint", err)
	}
	if len(*cmds) != 0 {
		t.Fatalf("missing runtime ran commands: %v", *cmds)
	}
	if _, statErr := os.Stat(BiliConfigPath()); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("missing runtime wrote the config: %v", statErr)
	}
	_ = out
}

// TestBiliDeployOwnOverridesReuse proves --own still deploys when the shared
// instance is alive: the flag exists so a machine that already runs 8787 can
// still get the dedicated window and config.
func TestBiliDeployOwnOverridesReuse(t *testing.T) {
	isolateBiliHome(t)
	setLang(t, "en")
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")
	cmds := recordCmds(t)
	out := captureOut(t)

	oldWait := waitBiliOwnFn
	waitBiliOwnFn = func(time.Duration) (string, bool) { return "0.1.219", true }
	t.Cleanup(func() { waitBiliOwnFn = oldWait })

	if err := deployBili(BiliDeployOptions{Own: true}); err != nil {
		t.Fatalf("deployBili(--own) = %v", err)
	}
	if len(*cmds) == 0 {
		t.Fatalf("--own ran no service command")
	}
	if _, err := os.Stat(BiliConfigPath()); err != nil {
		t.Fatalf("--own did not write the config: %v", err)
	}
	if _, err := os.Stat(biliServiceUnitPath()); runtime.GOOS != "windows" && err != nil {
		t.Fatalf("--own did not write the unit: %v", err)
	}
	if !strings.Contains(out.String(), "xylem-bili") {
		t.Fatalf("--own output does not mention the owned service:\n%s", out.String())
	}
}

// stubWindows makes the window probe hermetic: the deploy tests must not dial
// whatever gateway happens to run on this machine.
func stubWindows(t *testing.T, models []ModelInfo, err error) {
	t.Helper()
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) { return models, err }
}

// stubOwnReady keeps deploy from waiting 5s for a proxy the fake service never
// actually starts.
func stubOwnReady(t *testing.T) {
	t.Helper()
	oldWait := waitBiliOwnFn
	waitBiliOwnFn = func(time.Duration) (string, bool) { return "0.1.219", true }
	t.Cleanup(func() { waitBiliOwnFn = oldWait })
}

// TestBiliDeployWindowFlagEndToEnd is the deploy-level proof of --window: the
// declaration lands even though the gateway knows nothing.
func TestBiliDeployWindowFlagEndToEnd(t *testing.T) {
	isolateBiliHome(t)
	setLang(t, "en")
	useOrigins(t, "", "")
	recordCmds(t)
	out := captureOut(t)
	stubOwnReady(t)
	stubWindows(t, nil, errors.New("gateway down"))

	if err := deployBili(BiliDeployOptions{Own: true, Window: 200000}); err != nil {
		t.Fatalf("deployBili(--window) = %v", err)
	}
	providers, _ := readJSON(t, BiliConfigPath())["providers"].(map[string]any)
	route, _ := providers[UpstreamOrigin(defaultBiliGatewayURL)].(map[string]any)
	models, _ := route["models"].(map[string]any)
	entry, _ := models[AutoAlias].(map[string]any)
	if entry == nil || entry["context"] != float64(200000) {
		t.Fatalf("--window not declared: %#v", entry)
	}
	if strings.Contains(out.String(), "skipping") {
		t.Fatalf("--window still probed the gateway:\n%s", out.String())
	}
}

// TestBiliDeployAddsSessionsDirToExistingConfig is defect B at the deploy
// level: a config from before the session split gains sessions.dir, and the
// rest of the file survives.
func TestBiliDeployAddsSessionsDirToExistingConfig(t *testing.T) {
	isolateBiliHome(t)
	setLang(t, "en")
	useOrigins(t, "", "")
	recordCmds(t)
	out := captureOut(t)
	stubOwnReady(t)
	stubWindows(t, []ModelInfo{{Provider: "p", Name: "m", MaxContext: 131072}}, nil)

	path := BiliConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	old := "{\n  \"port\": 18790,\n  \"compress\": {\"nudgeGrowthTokens\": 50000}\n}\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := deployBili(BiliDeployOptions{Own: true}); err != nil {
		t.Fatalf("deployBili = %v", err)
	}
	doc := readJSON(t, path)
	sessions, _ := doc["sessions"].(map[string]any)
	if sessions["dir"] != BiliSessionsDir() {
		t.Fatalf("sessions.dir = %v, want %q", sessions["dir"], BiliSessionsDir())
	}
	compress, _ := doc["compress"].(map[string]any)
	if compress["nudgeGrowthTokens"] != float64(50000) {
		t.Fatalf("custom key lost: %#v", compress)
	}
	if !strings.Contains(out.String(), "sessions.dir") {
		t.Fatalf("the change was not reported:\n%s", out.String())
	}
}

// TestBiliServicePathEnvPutsNodeFirst proves the unit's PATH can find node even
// when the caller's PATH does not (graphical logins often lack an nvm dir).
func TestBiliServicePathEnvPutsNodeFirst(t *testing.T) {
	root := isolateBiliHome(t)
	t.Setenv("PATH", "/usr/bin:/bin")

	got := biliServicePathEnv()
	first := strings.Split(got, string(os.PathListSeparator))[0]
	if first != filepath.Join(root, "bin") {
		t.Fatalf("first PATH entry = %q, want the node/bili dir", first)
	}
	if !strings.Contains(got, "/usr/bin") {
		t.Fatalf("caller PATH was dropped: %q", got)
	}
}

// TestBiliStopOnlyNamesOwnService is the safety test for stop: every command
// the platform layer builds must target xylem-bili and nothing else. It fails
// loudly if a future edit ever points at the shared 8787 daemon.
func TestBiliStopOnlyNamesOwnService(t *testing.T) {
	isolateBiliHome(t)
	setLang(t, "en")
	cmds := recordCmds(t)
	captureOut(t)

	if err := stopBili(BiliStopOptions{}); err != nil {
		t.Fatalf("stopBili = %v", err)
	}
	if len(*cmds) == 0 {
		// Windows has no service manager and prints a hint instead.
		if runtime.GOOS != "windows" {
			t.Fatalf("stop produced no commands")
		}
		return
	}
	for _, c := range *cmds {
		// Linux names the unit xylem-bili.service, macOS the agent
		// com.xylem.bili; both carry "xylem", and neither allowed name does.
		if !strings.Contains(c, "xylem") {
			t.Fatalf("command %q does not identify the xylem-owned service", c)
		}
		for _, forbidden := range []string{"8787", "billion-context.service"} {
			if strings.Contains(c, forbidden) {
				t.Fatalf("command %q references %q", c, forbidden)
			}
		}
	}
}

// TestBiliStopPurgeDryRunNamesNothingForbidden repeats the check on the purge
// preview, which is the path most likely to grow an rm -rf by accident.
func TestBiliStopPurgeDryRunNamesNothingForbidden(t *testing.T) {
	isolateBiliHome(t)
	setLang(t, "en")
	cmds := recordCmds(t)
	out := captureOut(t)

	if err := stopBili(BiliStopOptions{Purge: true, DryRun: true}); err != nil {
		t.Fatalf("stopBili(dry-run) = %v", err)
	}
	if len(*cmds) != 0 {
		t.Fatalf("dry-run ran commands: %v", *cmds)
	}
	text := out.String()
	for _, forbidden := range []string{"8787", "billion-context.service"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("dry-run output references %q:\n%s", forbidden, text)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	if !strings.Contains(text, "xylem") {
		t.Fatalf("dry-run output does not name the xylem-owned service:\n%s", text)
	}
}
