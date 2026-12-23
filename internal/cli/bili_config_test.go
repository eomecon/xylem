// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goldenBiliConfig = `{
  "host": "127.0.0.1",
  "port": 18790,
  "mitm": {
    "domains": []
  },
  "network": {
    "allowPrivateHttpProviders": true
  },
  "providers": {
    "http://127.0.0.1:10178": {
      "models": {
        "other-model": {
          "context": 123
        }
      }
    }
  }
}
`

func writeGoldenConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "xylem.json")
	if err := os.WriteFile(path, []byte(goldenBiliConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return d
}

func TestUpstreamOrigin(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:10178/v1":         "http://127.0.0.1:10178",
		"http://127.0.0.1:10178":            "http://127.0.0.1:10178",
		"http://127.0.0.1:10178/":           "http://127.0.0.1:10178",
		"https://gw.example.com/v1":         "https://gw.example.com",
		"https://gw.example.com:8443/v1/":   "https://gw.example.com:8443",
		"http://127.0.0.1:10178/api/config": "http://127.0.0.1:10178",
	}
	for in, want := range cases {
		if got := UpstreamOrigin(in); got != want {
			t.Fatalf("UpstreamOrigin(%q) = %q, want %q", in, got, want)
		}
	}
	if got := UpstreamOrigin(""); got != "" {
		t.Fatalf("UpstreamOrigin(\"\") = %q", got)
	}
}

// TestDeclareModelWindowPreservesOtherKeys is the golden guard: only the new
// model entry may appear, everything already in the file must survive.
func TestDeclareModelWindowPreservesOtherKeys(t *testing.T) {
	path := writeGoldenConfig(t)

	changed, err := DeclareModelWindow(path, "http://127.0.0.1:10178", AutoAlias, 200000, 8192)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("changed = false for a fresh declaration")
	}

	got := readJSON(t, path)

	// Top-level scalars and the untouched blocks.
	if got["host"] != "127.0.0.1" || got["port"] != float64(18790) {
		t.Fatalf("host/port changed: %v/%v", got["host"], got["port"])
	}
	mitm, _ := got["mitm"].(map[string]any)
	if mitm == nil {
		t.Fatal("mitm block disappeared")
	}
	if d, ok := mitm["domains"].([]any); !ok || len(d) != 0 {
		t.Fatalf("mitm.domains changed: %#v", mitm["domains"])
	}
	network, _ := got["network"].(map[string]any)
	if network == nil || network["allowPrivateHttpProviders"] != true {
		t.Fatalf("network block changed: %#v", network)
	}

	// The pre-existing model under the same route must survive with its value.
	providers, _ := got["providers"].(map[string]any)
	route, _ := providers["http://127.0.0.1:10178"].(map[string]any)
	models, _ := route["models"].(map[string]any)
	other, _ := models["other-model"].(map[string]any)
	if other == nil || other["context"] != float64(123) {
		t.Fatalf("other-model changed: %#v", models["other-model"])
	}

	// The new entry carries both values.
	entry, _ := models[AutoAlias].(map[string]any)
	if entry == nil {
		t.Fatalf("%s was not added", AutoAlias)
	}
	if entry["context"] != float64(200000) {
		t.Fatalf("context = %v", entry["context"])
	}
	if entry["output"] != float64(8192) {
		t.Fatalf("output = %v", entry["output"])
	}

	// A .bak file next to the config, holding the original body.
	matches, err := filepath.Glob(path + ".bak-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("backup files = %v", matches)
	}
	backup, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(backup) != goldenBiliConfig {
		t.Fatalf("backup is not the original body:\n%s", backup)
	}
}

// TestDeclareModelWindowNoopWithoutContext proves ctx=0 touches nothing: no
// read-modify-write, no backup, no change.
func TestDeclareModelWindowNoopWithoutContext(t *testing.T) {
	path := writeGoldenConfig(t)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	for _, ctx := range []int{0, -5} {
		changed, err := DeclareModelWindow(path, "http://127.0.0.1:10178", AutoAlias, ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if changed {
			t.Fatalf("ctx=%d reported a change", ctx)
		}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != goldenBiliConfig {
		t.Fatalf("file changed with ctx=0:\n%s", body)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("file was rewritten with ctx=0")
	}
	if matches, _ := filepath.Glob(path + ".bak-*"); len(matches) != 0 {
		t.Fatalf("ctx=0 created backups: %v", matches)
	}
}

// TestDeclareModelWindowIdempotent proves a second identical call leaves the
// file alone (no backup churn on every deploy).
func TestDeclareModelWindowIdempotent(t *testing.T) {
	path := writeGoldenConfig(t)
	if _, err := DeclareModelWindow(path, "http://127.0.0.1:10178", AutoAlias, 200000, 0); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	changed, err := DeclareModelWindow(path, "http://127.0.0.1:10178", AutoAlias, 200000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("second identical call reported a change")
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("file changed on a no-op:\n%s\n---\n%s", first, second)
	}
	if matches, _ := filepath.Glob(path + ".bak-*"); len(matches) != 1 {
		t.Fatalf("no-op created an extra backup: %v", matches)
	}
}

// TestDeclareModelWindowCreatesMissingFile proves a first deploy (no config
// yet) still produces a usable document rather than an error.
func TestDeclareModelWindowCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "xylem.json")
	changed, err := DeclareModelWindow(path, "http://127.0.0.1:10178", AutoAlias, 131072, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("changed = false on first write")
	}
	got := readJSON(t, path)
	providers, _ := got["providers"].(map[string]any)
	route, _ := providers["http://127.0.0.1:10178"].(map[string]any)
	models, _ := route["models"].(map[string]any)
	entry, _ := models[AutoAlias].(map[string]any)
	if entry == nil || entry["context"] != float64(131072) {
		t.Fatalf("entry = %#v", entry)
	}
}

// TestDeclareModelWindowKeepsCustomTopLevelKeys proves an unknown block (a
// hand-tuned compress tuning section) survives the read-modify-write.
func TestDeclareModelWindowKeepsCustomTopLevelKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "xylem.json")
	custom := `{"port":18790,"compress":{"nudgeGrowthTokens":50000}}`
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DeclareModelWindow(path, "http://127.0.0.1:10178", AutoAlias, 100000, 0); err != nil {
		t.Fatal(err)
	}
	got := readJSON(t, path)
	comp, _ := got["compress"].(map[string]any)
	if comp == nil || comp["nudgeGrowthTokens"] != float64(50000) {
		t.Fatalf("custom compress block changed: %#v", got["compress"])
	}
	if got["port"] != float64(18790) {
		t.Fatalf("port changed: %v", got["port"])
	}
}

// TestDeclareGatewayWindowWritesDeclaredEntry covers the deploy-side helper,
// with the model list injected so nothing dials a gateway.
func TestDeclareGatewayWindowWritesDeclaredEntry(t *testing.T) {
	setLang(t, "en")
	isolateBiliHome(t) // no local model table: the catalog min is the only source
	path := writeGoldenConfig(t)
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		return []ModelInfo{
			{Provider: "p", Name: "big", MaxContext: 400000},
			{Provider: "p", Name: "small", MaxContext: 131072},
		}, nil
	}
	out := captureOut(t)

	declareGatewayWindow(path, "http://127.0.0.1:10178/v1", 0)

	got := readJSON(t, path)
	providers, _ := got["providers"].(map[string]any)
	route, _ := providers["http://127.0.0.1:10178"].(map[string]any)
	models, _ := route["models"].(map[string]any)
	entry, _ := models[AutoAlias].(map[string]any)
	if entry == nil || entry["context"] != float64(131072) {
		t.Fatalf("auto-min window not declared: %#v", entry)
	}
	if !strings.Contains(out.String(), "declared") {
		t.Fatalf("no declaration line:\n%s", out.String())
	}
}

// TestDeclareGatewayWindowSkipsUnreachable proves a dead gateway is a warning,
// not an error, and that the config is untouched.
func TestDeclareGatewayWindowSkipsUnreachable(t *testing.T) {
	setLang(t, "en")
	path := writeGoldenConfig(t)
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		return nil, os.ErrDeadlineExceeded
	}
	out := captureOut(t)

	declareGatewayWindow(path, "http://127.0.0.1:10178", 0)

	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != goldenBiliConfig {
		t.Fatalf("config changed after a failed fetch:\n%s", body)
	}
	if !strings.Contains(out.String(), "skipping") {
		t.Fatalf("no skip warning:\n%s", out.String())
	}
}

// TestDeclareGatewayWindowHonorsOverride proves --window wins and skips the
// probe: the escape hatch must work even with a gateway that cannot be reached.
func TestDeclareGatewayWindowHonorsOverride(t *testing.T) {
	setLang(t, "en")
	path := writeGoldenConfig(t)
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		t.Fatal("--window must skip /v1/models")
		return nil, nil
	}
	out := captureOut(t)

	declareGatewayWindow(path, "http://127.0.0.1:10178", 262144)

	got := readJSON(t, path)
	providers, _ := got["providers"].(map[string]any)
	route, _ := providers["http://127.0.0.1:10178"].(map[string]any)
	models, _ := route["models"].(map[string]any)
	entry, _ := models[AutoAlias].(map[string]any)
	if entry == nil || entry["context"] != float64(262144) {
		t.Fatalf("override not declared: %#v", entry)
	}
	if !strings.Contains(out.String(), "source flag") {
		t.Fatalf("override should be reported as source flag:\n%s", out.String())
	}
}

// TestResolveBiliWindowFallsBackToTable is defect A: the real gateway listed
// its models without context_length, WindowFor read that as "unknown", and the
// declaration was skipped. The local model table has the numbers.
func TestResolveBiliWindowFallsBackToTable(t *testing.T) {
	withSavedTable(t, `{"version":2,"source":"test","models":[
	  {"id":"deepseek-v4-1-flash-261017","input":1000000,"output":384000},
	  {"id":"small-model","input":131072,"output":8192}]}`)
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		// The gateway reports no limits, as the real one did.
		return []ModelInfo{
			{Provider: "ha-gateway", Name: "doubao/deepseek-v4-1-flash-261017"},
			{Provider: "ha-gateway", Name: "small-model"},
		}, nil
	}

	ctx, source, unresolved, err := resolveBiliWindow("http://127.0.0.1:10178", 0)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if ctx != 131072 {
		t.Fatalf("ctx = %d, want the auto-min 131072 from the table", ctx)
	}
	if source != "auto-min+table" {
		t.Fatalf("source = %q, want auto-min+table", source)
	}
	if len(unresolved) != 0 {
		t.Fatalf("unresolved = %v, both models carry a table window", unresolved)
	}
}

// TestResolveBiliWindowMatchesModelsAutoRow is the regression for the 1000000
// defect. The gateway listed four entries and none carried context_length:
// `auto`, `xylem-auto-1.1`, `doubao/deepseek-v4-1-flash-261017` (table 1M) and
// `gemini/gemini-helium` (unknown to the table). Models() drops the two alias
// rows, so the catalog minimum came out as the 1M model; the window the alias
// should declare is the one `xylem models` prints for `auto`, 128000.
func TestResolveBiliWindowMatchesModelsAutoRow(t *testing.T) {
	withSavedTable(t, `{"version":2,"source":"test","models":[
	  {"id":"auto","display":"Auto Route","input":128000,"output":16384},
	  {"id":"deepseek-v4-1-flash-261017","input":1000000,"output":384000}]}`)
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		// The two alias rows are what the gateway sends; Models() filters them,
		// so the routable set is just the two real models, with no limits.
		return []ModelInfo{
			{Provider: "ha-gateway", Name: "doubao/deepseek-v4-1-flash-261017"},
			{Provider: "ha-gateway", Name: "gemini/gemini-helium"},
		}, nil
	}

	ctx, source, unresolved, err := resolveBiliWindow("http://127.0.0.1:10178", 0)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if ctx != 128000 {
		t.Fatalf("ctx = %d, want 128000 (the table's auto row), not the 1M catalog minimum", ctx)
	}
	if source != "auto-min+table" {
		t.Fatalf("source = %q, want auto-min+table", source)
	}
	// gemini-helium is routable but nothing knows its window: it must be named,
	// not silently dropped, so the caller can say the bound may be too high.
	if len(unresolved) != 1 || unresolved[0] != "gemini/gemini-helium" {
		t.Fatalf("unresolved = %v, want [gemini/gemini-helium]", unresolved)
	}
}

// TestResolveBiliWindowWithoutAutoRowIsConservative pins the fallback when the
// table has no `auto` row: the known minimum still wins over an unknown model,
// and that unknown model is reported rather than assumed satisfiable.
func TestResolveBiliWindowWithoutAutoRowIsConservative(t *testing.T) {
	withSavedTable(t, `{"version":2,"source":"test","models":[
	  {"id":"known-model","input":131072,"output":8192}]}`)
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		return []ModelInfo{
			{Provider: "p", Name: "known-model"},
			{Provider: "p", Name: "gateway-only-alias"},
		}, nil
	}

	ctx, source, unresolved, err := resolveBiliWindow("http://127.0.0.1:10178", 0)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if ctx != 131072 || source != "auto-min+table" {
		t.Fatalf("got ctx=%d source=%s, want 131072/auto-min+table", ctx, source)
	}
	if len(unresolved) != 1 || unresolved[0] != "gateway-only-alias" {
		t.Fatalf("unresolved = %v", unresolved)
	}
}

// TestDeclareGatewayWindowFallsBackToTable is the same fix at the deploy level:
// the declaration actually lands in the file.
func TestDeclareGatewayWindowFallsBackToTable(t *testing.T) {
	setLang(t, "en")
	withSavedTable(t, `{"version":2,"source":"test","models":[
	  {"id":"mystery-model","input":65536,"output":8192}]}`)
	path := writeGoldenConfig(t)
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		return []ModelInfo{{Provider: "p", Name: "mystery-model"}}, nil
	}
	out := captureOut(t)

	declareGatewayWindow(path, "http://127.0.0.1:10178", 0)

	providers, _ := readJSON(t, path)["providers"].(map[string]any)
	route, _ := providers["http://127.0.0.1:10178"].(map[string]any)
	models, _ := route["models"].(map[string]any)
	entry, _ := models[AutoAlias].(map[string]any)
	if entry == nil || entry["context"] != float64(65536) {
		t.Fatalf("table window not declared: %#v", entry)
	}
	if !strings.Contains(out.String(), "declared") {
		t.Fatalf("no declaration line:\n%s", out.String())
	}
}

// TestDeclareGatewayWindowWarnsWhenNothingKnown proves the silent skip is
// gone: with no window anywhere the user sees a warning naming --window, and
// the config is left alone.
func TestDeclareGatewayWindowWarnsWhenNothingKnown(t *testing.T) {
	setLang(t, "en")
	withSavedTable(t, `{"version":2,"source":"test","models":[]}`)
	path := writeGoldenConfig(t)
	old := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = old })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		return []ModelInfo{{Provider: "p", Name: "mystery-model"}}, nil
	}
	out := captureOut(t)

	declareGatewayWindow(path, "http://127.0.0.1:10178", 0)

	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != goldenBiliConfig {
		t.Fatalf("config changed with no known window:\n%s", body)
	}
	text := out.String()
	if !strings.Contains(text, "no context declaration") {
		t.Fatalf("no warning:\n%s", text)
	}
	if !strings.Contains(text, "--window") {
		t.Fatalf("warning does not name the escape hatch:\n%s", text)
	}
}

// withSavedTable writes the synced model table where modelspec reads it, so a
// test can control the table without the machine's own copy leaking in.
func withSavedTable(t *testing.T, table string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XYLEM_CLIENT_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestBiliServicePathEnvDropsCallerPathLeak is the Slice 4 regression: the
// unit must not inherit the caller's PATH, which would bake in whatever nvm or
// venv happened to be active.
func TestBiliServicePathEnvDropsCallerPathLeak(t *testing.T) {
	isolateBiliHome(t)
	leak := "/tmp/bili-probe-should-not-leak"
	t.Setenv("PATH", leak+string(os.PathListSeparator)+"/usr/bin:/bin")

	got := biliServicePathEnv()
	if strings.Contains(got, leak) {
		t.Fatalf("unit PATH carries the caller's directory: %q", got)
	}
	parts := strings.Split(got, string(os.PathListSeparator))
	for _, p := range parts {
		if p == "" {
			t.Fatalf("empty PATH entry in %q", got)
		}
		if !strings.HasPrefix(p, "/") {
			t.Fatalf("non-absolute PATH entry %q in %q", p, got)
		}
	}
	// The fallback floor is still there, and the node/bili dir leads.
	if !strings.Contains(got, "/usr/local/bin") || !strings.Contains(got, "/bin") {
		t.Fatalf("fallback PATH missing: %q", got)
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if seen[p] {
			t.Fatalf("duplicate PATH entry %q in %q", p, got)
		}
		seen[p] = true
	}
}

// ownConfigFixture writes a bili config at BiliConfigPath and returns the path.
func ownConfigFixture(t *testing.T) string {
	t.Helper()
	path := BiliConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(goldenBiliConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestRefreshOwnWindowDeclarationModeGate proves reuse and absent touch
// nothing: the shared daemon's config is not ours, and with nothing deployed
// there is no file to update.
func TestRefreshOwnWindowDeclarationModeGate(t *testing.T) {
	for _, mode := range []string{"reuse", "absent"} {
		t.Run(mode, func(t *testing.T) {
			isolateBiliHome(t)
			own := fakeBili(t, "0.1.219")
			switch mode {
			case "reuse":
				useOrigins(t, own.URL, "")
			case "absent":
				useOrigins(t, "", "")
			}
			path := ownConfigFixture(t)
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}

			oldFetch := fetchWindowModels
			t.Cleanup(func() { fetchWindowModels = oldFetch })
			fetched := false
			fetchWindowModels = func(string) ([]ModelInfo, error) {
				fetched = true
				return []ModelInfo{{Name: "m", MaxContext: 131072}}, nil
			}

			changed, err := RefreshOwnWindowDeclaration("http://127.0.0.1:10178")
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if changed {
				t.Fatal("changed = true outside the own mode")
			}
			if fetched {
				t.Fatal("the gateway was dialled outside the own mode")
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(body) != goldenBiliConfig {
				t.Fatalf("config changed:\n%s", body)
			}
			after, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !after.ModTime().Equal(before.ModTime()) {
				t.Fatal("config mtime changed")
			}
		})
	}
}

// TestRefreshOwnWindowDeclarationUpdatesContext proves own mode rewrites the
// declaration when the gateway's window set changed.
func TestRefreshOwnWindowDeclarationUpdatesContext(t *testing.T) {
	isolateBiliHome(t)
	own := fakeBili(t, "0.1.219")
	useOrigins(t, "", own.URL)
	path := ownConfigFixture(t)

	oldFetch := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = oldFetch })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		return []ModelInfo{
			{Name: "big", MaxContext: 400000},
			{Name: "small", MaxContext: 65536},
		}, nil
	}

	changed, err := RefreshOwnWindowDeclaration("http://127.0.0.1:10178/v1")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !changed {
		t.Fatal("changed = false for a first declaration")
	}
	got := readJSON(t, path)
	providers, _ := got["providers"].(map[string]any)
	route, _ := providers["http://127.0.0.1:10178"].(map[string]any)
	models, _ := route["models"].(map[string]any)
	entry, _ := models[AutoAlias].(map[string]any)
	if entry == nil || entry["context"] != float64(65536) {
		t.Fatalf("declaration not written with the auto-min window: %#v", entry)
	}

	// A second identical pass is a no-op.
	changed, err = RefreshOwnWindowDeclaration("http://127.0.0.1:10178")
	if err != nil || changed {
		t.Fatalf("second pass changed=%v err=%v", changed, err)
	}

	// A changed model set rewrites the number.
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		return []ModelInfo{{Name: "small", MaxContext: 32768}}, nil
	}
	changed, err = RefreshOwnWindowDeclaration("http://127.0.0.1:10178")
	if err != nil || !changed {
		t.Fatalf("model-set change not picked up: changed=%v err=%v", changed, err)
	}
	got = readJSON(t, path)
	providers, _ = got["providers"].(map[string]any)
	route, _ = providers["http://127.0.0.1:10178"].(map[string]any)
	models, _ = route["models"].(map[string]any)
	entry, _ = models[AutoAlias].(map[string]any)
	if entry["context"] != float64(32768) {
		t.Fatalf("context not refreshed: %v", entry["context"])
	}
}

// TestRefreshOwnWindowDeclarationGatewayDown proves an unreachable gateway is
// a warning-level error and never rewrites the file.
func TestRefreshOwnWindowDeclarationGatewayDown(t *testing.T) {
	isolateBiliHome(t)
	own := fakeBili(t, "0.1.219")
	useOrigins(t, "", own.URL)
	path := ownConfigFixture(t)

	oldFetch := fetchWindowModels
	t.Cleanup(func() { fetchWindowModels = oldFetch })
	fetchWindowModels = func(string) ([]ModelInfo, error) {
		return nil, os.ErrDeadlineExceeded
	}

	changed, err := RefreshOwnWindowDeclaration("http://127.0.0.1:10178")
	if err == nil {
		t.Fatal("no error for an unreachable gateway")
	}
	if changed {
		t.Fatal("changed = true with no models")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != goldenBiliConfig {
		t.Fatalf("config changed after a failed refresh:\n%s", body)
	}
}
