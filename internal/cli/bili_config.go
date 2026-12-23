// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/eomecon/xylem/internal/fsx"
	"github.com/eomecon/xylem/internal/i18n"
	"github.com/eomecon/xylem/internal/modelspec"
)

// billion-context resolves a model's context window from, in order: the
// request itself, a per-route `models.<name>.context` declaration, the
// models.dev registry, and its built-in table. Behind the gateway the routed
// model is opaque to it, so the window has to be declared.
//
// The declaration lives under providers[<upstream URL>], where <upstream> is
// the host the proxy forwards to — the gateway, not the proxy itself. Agents
// are pointed at <bili>/bili/http://127.0.0.1:10178/v1, so the upstream is
// http://127.0.0.1:10178. Writing the proxy's own origin here is a route miss
// and the declaration is silently ignored.

// UpstreamOrigin reduces a gateway base URL to scheme://host[:port]. The agent
// config appends /v1; the declaration key does not.
func UpstreamOrigin(gateway string) string {
	gateway = strings.TrimSpace(gateway)
	if gateway == "" {
		return ""
	}
	u, err := url.Parse(gateway)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return strings.TrimRight(gateway, "/")
	}
	return u.Scheme + "://" + u.Host
}

// patchBiliConfig applies mutate to the JSON document at configPath and writes
// it back only when mutate reports a change. A missing file is treated as an
// empty document, so the first write still produces something bili accepts.
// Every other key is left alone; only the touched subtree is re-serialized.
func patchBiliConfig(configPath string, mutate func(doc map[string]any) bool) (changed bool, err error) {
	doc := map[string]any{}
	raw, readErr := os.ReadFile(configPath)
	switch {
	case readErr == nil:
		if err := json.Unmarshal(raw, &doc); err != nil {
			return false, fmt.Errorf("%s: %w", configPath, err)
		}
		if doc == nil {
			doc = map[string]any{}
		}
	case os.IsNotExist(readErr):
		// First write: an empty document plus whatever mutate adds.
	default:
		return false, readErr
	}
	if !mutate(doc) {
		return false, nil
	}
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false, err
	}
	body = append(body, '\n')
	if _, err := backupFile(configPath); err != nil {
		return false, err
	}
	if err := fsx.WriteFileAtomic(configPath, body, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// DeclareModelWindow writes providers[upstream].models[model].context (and
// output when out > 0) into a bili config, leaving every other key untouched.
// ctx <= 0 means "nothing known": the file is not read or written and
// changed is false.
//
// The value is a window hint, not a truncation cap, so a wrong-but-present
// number is worse than no number: callers must pass 0 when they do not know.
func DeclareModelWindow(configPath, upstream, model string, ctx, out int) (changed bool, err error) {
	if ctx <= 0 || upstream == "" || model == "" || configPath == "" {
		return false, nil
	}

	doc := map[string]any{}
	raw, readErr := os.ReadFile(configPath)
	switch {
	case readErr == nil:
		if err := json.Unmarshal(raw, &doc); err != nil {
			return false, fmt.Errorf("%s: %w", configPath, err)
		}
		if doc == nil {
			doc = map[string]any{}
		}
	case os.IsNotExist(readErr):
		// A first deploy without a config file: writing a fresh one with just
		// the providers block is still useful and matches what bili accepts.
	default:
		return false, readErr
	}

	providers, _ := doc["providers"].(map[string]any)
	if providers == nil {
		providers = map[string]any{}
	}
	route, _ := providers[upstream].(map[string]any)
	if route == nil {
		route = map[string]any{}
	}
	models, _ := route["models"].(map[string]any)
	if models == nil {
		models = map[string]any{}
	}
	entry, _ := models[model].(map[string]any)
	if entry == nil {
		entry = map[string]any{}
	}

	entryChanged := false
	if asInt(entry["context"]) != ctx {
		entry["context"] = ctx
		entryChanged = true
	}
	if out > 0 && asInt(entry["output"]) != out {
		entry["output"] = out
		entryChanged = true
	}
	if !entryChanged {
		return false, nil
	}

	models[model] = entry
	route["models"] = models
	providers[upstream] = route
	doc["providers"] = providers

	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false, err
	}
	body = append(body, '\n')
	if _, err := backupFile(configPath); err != nil {
		return false, err
	}
	if err := fsx.WriteFileAtomic(configPath, body, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// DeclaredModelWindow reports the window already written for one model, or 0.
// It reads without touching the file, so `xylem bili status` can say whether
// the owned instance carries a declaration.
func DeclaredModelWindow(configPath, upstream, model string) int {
	if configPath == "" || upstream == "" || model == "" {
		return 0
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return 0
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return 0
	}
	providers, _ := doc["providers"].(map[string]any)
	route, _ := providers[upstream].(map[string]any)
	models, _ := route["models"].(map[string]any)
	entry, _ := models[model].(map[string]any)
	return asInt(entry["context"])
}

// asInt normalizes the JSON number types encoding/json produces.
func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	}
	return 0
}

// fetchWindowModels is the gateway model list the window declaration is
// computed from. It is a variable so tests never dial a real gateway.
var fetchWindowModels = func(gatewayURL string) ([]ModelInfo, error) {
	gw := NewGateway(gatewayURL, "")
	gw.HTTP.Timeout = 5 * time.Second
	return gw.Models()
}

// fillWindowsFromTable stamps the local model table onto catalog entries the
// gateway did not annotate. The gateway only reports a window when its own
// config carries one; a provider registered by name alone comes back without
// context_length, and reading "0" as "the truth" is what made the declaration
// silently disappear. Returns how many entries were filled.
func fillWindowsFromTable(models []ModelInfo) int {
	filled := 0
	for i := range models {
		if models[i].MaxContext > 0 {
			continue
		}
		name := models[i].Name
		if name == "" {
			name = models[i].ID
		}
		if spec, ok := modelspec.Lookup(name); ok && spec.Input > 0 {
			models[i].MaxContext = spec.Input
			filled++
		}
	}
	return filled
}

// autoTableWindow is the window the model table publishes for smart selection
// itself — the same row `xylem models` prints as `auto`. It is the table's own
// statement of a lower bound, and it is the source `resolveBiliWindow` must
// agree with: the catalog minimum alone can be larger, because a routable model
// whose window nothing knows (e.g. a gateway alias such as `gemini-helium`) is
// skipped instead of pulling the minimum down.
//
// A missing row is not an error: the catalog minimum is then all there is.
func autoTableWindow() (ctx int, ok bool) {
	spec, found := modelspec.Lookup("auto")
	if !found || spec.Input <= 0 {
		return 0, false
	}
	return spec.Input, true
}

// resolveBiliWindow is the one place a declared window is decided. override
// (the --window flag) wins and skips the probe entirely; otherwise the gateway
// catalog is filled from the local model table and the auto lower bound is
// taken as the minimum of
//
//   - every routable model whose window is known (catalog value, else table),
//   - the table's own `auto` row, when it has one.
//
// The second term is what keeps this equal to the `auto` line `xylem models`
// prints. Without it a routable model with no known window is silently dropped
// from the minimum, which pushes the declared bound *up*: the alias could be
// routed to that smaller model and the oversized declaration would turn "save
// tokens" into "upstream 400".
//
// unresolved lists the routable models that stayed unknown after the table fill.
// They cannot be shown to satisfy any bound, so the declared number is an upper
// bound on the true lower bound; callers warn about them rather than dropping
// them. A zero ctx means nothing at all is known.
func resolveBiliWindow(gatewayURL string, override int) (ctx int, source string, unresolved []string, err error) {
	if override > 0 {
		return override, "flag", nil, nil
	}
	models, err := fetchWindowModels(gatewayURL)
	if err != nil {
		return 0, "", nil, err
	}
	filled := fillWindowsFromTable(models)
	for _, m := range models {
		if m.MaxContext > 0 {
			continue
		}
		name := m.Name
		if name == "" {
			name = m.ID
		}
		if name != "" && name != "auto" && name != AutoAlias {
			unresolved = append(unresolved, name)
		}
	}

	ctx, _, _ = WindowFor("auto", models)
	catalog := ctx
	auto, hasAuto := autoTableWindow()
	if hasAuto && (ctx == 0 || auto < ctx) {
		ctx = auto
	}
	switch {
	case ctx == 0:
		source = "unknown"
	case filled > 0 || (hasAuto && ctx < catalog) || catalog == 0:
		source = "auto-min+table"
	default:
		source = "auto-min"
	}
	return ctx, source, unresolved, nil
}

// declareGatewayWindow records the resolved window against the owned bili
// instance. A gateway that cannot be reached, or a model set with no known
// window, is a warning, never a deploy failure: compression still works with
// bili's fallback window. The warning names the flag that fixes it, because a
// silently missing declaration is how this went wrong the first time.
//
// It reports whether the file changed; callers that only want the side effect
// (and a printed line) can ignore the boolean.
func declareGatewayWindow(configPath, gatewayURL string, override int) bool {
	origin := UpstreamOrigin(gatewayURL)
	if origin == "" {
		return false
	}
	ctx, source, unresolved, err := resolveBiliWindow(gatewayURL, override)
	if err != nil {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.window_skipped", err))
		return false
	}
	if ctx <= 0 {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.window_unknown", origin))
		return false
	}
	if len(unresolved) > 0 {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.window_unresolved", strings.Join(unresolved, ", "), ctx))
	}
	changed, err := DeclareModelWindow(configPath, origin, AutoAlias, ctx, 0)
	if err != nil {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.window_failed", err))
		return false
	}
	if changed {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.window_declared", origin, AutoAlias, ctx, source))
	} else {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.window_kept", origin, AutoAlias, ctx))
	}
	return changed
}

// RefreshOwnWindowDeclaration re-reads the gateway's model list and updates
// the window declaration on the xylem-owned instance, so a model set that
// changed since the last deploy does not leave a stale number behind.
//
// It acts only when ProbeCompress reports the owned instance: the shared 8787
// daemon's config belongs to someone else, and with nothing deployed there is
// no file to update. A gateway that cannot be reached returns a warning-level
// error; callers print it and continue.
func RefreshOwnWindowDeclaration(gatewayURL string) (changed bool, err error) {
	changed, _, err = refreshOwnWindow(gatewayURL)
	return changed, err
}

// refreshOwnWindow is RefreshOwnWindowDeclaration plus the resolved window, so
// the TUI can show the number it recorded.
func refreshOwnWindow(gatewayURL string) (changed bool, ctx int, err error) {
	if st := ProbeCompress(); st.Mode != compressModeOwn {
		return false, 0, nil
	}
	origin := UpstreamOrigin(gatewayURL)
	if origin == "" {
		return false, 0, nil
	}
	ctx, _, _, err = resolveBiliWindow(gatewayURL, 0)
	if err != nil {
		return false, 0, fmt.Errorf(i18n.T("bili.deploy.window_skipped"), err)
	}
	if ctx <= 0 {
		return false, 0, fmt.Errorf(i18n.T("bili.deploy.window_unknown"), origin)
	}
	changed, err = DeclareModelWindow(BiliConfigPath(), origin, AutoAlias, ctx, 0)
	return changed, ctx, err
}
