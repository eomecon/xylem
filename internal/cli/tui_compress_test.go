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

	"github.com/eomecon/xylem/internal/i18n"
)

// compressTUI builds a TUI parked on the model stage with one routable model.
func compressTUI(t *testing.T, base string) *tui {
	t.Helper()
	m := newTUI(NewGateway(base, ""), "", "")
	m.st = stModel
	m.models = []ModelInfo{{Provider: "p", Name: "m", MaxContext: 200000}}
	m.mIdx = 1 // a concrete model, so the alias is not "auto"
	return m
}

// runProbe executes the probe command stModel's Enter returns and feeds the
// result back, the way bubbletea would.
func runProbe(t *testing.T, m *tui, cmd tea.Cmd) *tui {
	t.Helper()
	if cmd == nil {
		t.Fatal("model Enter returned no probe command")
	}
	msg := cmd()
	return feed(t, m, msg)
}

// feed hands one message to Update and returns the new model.
func feed(t *testing.T, m *tui, msg tea.Msg) *tui {
	t.Helper()
	next, _ := m.Update(msg)
	got, ok := next.(*tui)
	if !ok {
		t.Fatalf("Update returned %T", next)
	}
	return got
}

// pressEnter advances one stage.
func pressEnter(t *testing.T, m *tui) *tui {
	t.Helper()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got, ok := next.(*tui)
	if !ok {
		t.Fatalf("Update returned %T", next)
	}
	return got
}

// TestCompressStageReuse proves a running shared instance is displayed with
// its endpoint and version, and that continuing derives the proxy base URL.
func TestCompressStageReuse(t *testing.T) {
	isolateTUIConfig(t)
	setLang(t, "en")
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")

	m := compressTUI(t, "http://127.0.0.1:10178")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	if m.st != stCompress {
		t.Fatalf("stage = %v, want stCompress", m.st)
	}
	m = runProbe(t, m, cmd)
	if m.compress.Mode != compressModeReuse {
		t.Fatalf("mode = %q", m.compress.Mode)
	}

	view := m.View().Content
	for _, want := range []string{"reusing", reuse.URL, "0.1.219"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}

	m = pressEnter(t, m)
	if m.st != stConfirm {
		t.Fatalf("stage = %v, want stConfirm", m.st)
	}
	want := reuse.URL + "/bili/http://127.0.0.1:10178"
	if m.agentBaseURL != want {
		t.Fatalf("agentBaseURL = %q, want %q", m.agentBaseURL, want)
	}
	if !strings.Contains(m.View().Content, "via compression") {
		t.Fatalf("confirm view does not mention compression:\n%s", m.View().Content)
	}
}

// TestCompressStageOwn proves the xylem-owned instance is reported as such.
func TestCompressStageOwn(t *testing.T) {
	isolateTUIConfig(t)
	setLang(t, "en")
	own := fakeBili(t, "0.1.220")
	useOrigins(t, "", own.URL)

	m := compressTUI(t, "http://127.0.0.1:10178")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	m = runProbe(t, m, cmd)
	if m.compress.Mode != compressModeOwn {
		t.Fatalf("mode = %q", m.compress.Mode)
	}
	view := m.View().Content
	for _, want := range []string{"xylem-owned", own.URL, "0.1.220"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}

// TestCompressStageAbsentContinuesDirect proves that with nothing deployed and
// no runtime, Enter keeps the direct gateway and offers no deploy action.
func TestCompressStageAbsentContinuesDirect(t *testing.T) {
	isolateTUIConfig(t)
	setLang(t, "en")
	useOrigins(t, "", "")
	oldLook := lookPathFn
	lookPathFn = func(string) (string, error) { return "", os.ErrNotExist }
	t.Cleanup(func() { lookPathFn = oldLook })

	m := compressTUI(t, "http://127.0.0.1:10178")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	m = runProbe(t, m, cmd)
	if m.compress.Mode != compressModeAbsent {
		t.Fatalf("mode = %q", m.compress.Mode)
	}
	view := m.View().Content
	if !strings.Contains(view, "not deployed") {
		t.Fatalf("view does not say it is not deployed:\n%s", view)
	}
	if strings.Contains(view, " d deploy") {
		t.Fatalf("deploy action offered without a runtime:\n%s", view)
	}

	// "d" must be inert here.
	afterD, cmdD := m.Update(tea.KeyPressMsg{Text: "d", Code: 'd'})
	if cmdD != nil {
		t.Fatalf("d started a command without a runtime")
	}
	if afterD.(*tui).st != stCompress {
		t.Fatalf("d left the stage")
	}

	m = pressEnter(t, m)
	if m.st != stConfirm {
		t.Fatalf("stage = %v, want stConfirm", m.st)
	}
	if m.agentBaseURL != "http://127.0.0.1:10178" {
		t.Fatalf("agentBaseURL = %q, want the direct gateway", m.agentBaseURL)
	}
	if strings.Contains(m.agentBaseURL, "/bili/") {
		t.Fatalf("absent derived a proxy URL: %q", m.agentBaseURL)
	}
	if !strings.Contains(m.View().Content, "direct (compression off)") {
		t.Fatalf("confirm view does not say direct:\n%s", m.View().Content)
	}
}

// TestCompressStageDeployAction proves "d" is offered only with a runtime and
// starts the deploy command.
func TestCompressStageDeployAction(t *testing.T) {
	isolateTUIConfig(t)
	setLang(t, "en")
	useOrigins(t, "", "")
	oldLook := lookPathFn
	lookPathFn = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	t.Cleanup(func() { lookPathFn = oldLook })

	m := compressTUI(t, "http://127.0.0.1:10178")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	m = runProbe(t, m, cmd)
	if !m.compress.RuntimeOK {
		t.Fatalf("runtime reported missing")
	}
	if !strings.Contains(m.View().Content, "d deploy") {
		t.Fatalf("deploy hint missing:\n%s", m.View().Content)
	}
	_, cmdD := m.Update(tea.KeyPressMsg{Text: "d", Code: 'd'})
	if cmdD == nil {
		t.Fatal("d did not start a command")
	}
}

// TestCompressStageEscGoesDirect proves Esc advances with the direct gateway
// instead of failing the run.
func TestCompressStageEscGoesDirect(t *testing.T) {
	isolateTUIConfig(t)
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")

	m := compressTUI(t, "http://127.0.0.1:10178")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	m = runProbe(t, m, cmd)

	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(*tui)
	if m.st != stConfirm {
		t.Fatalf("stage = %v, want stConfirm", m.st)
	}
	if m.agentBaseURL != "http://127.0.0.1:10178" {
		t.Fatalf("agentBaseURL = %q, want direct", m.agentBaseURL)
	}
}

// TestTUIGatewayFileNeverCarriesProxy is the regression guard for this slice:
// the remembered address stays the direct gateway even when the TUI has just
// decided to write agents through the proxy.
func TestTUIGatewayFileNeverCarriesProxy(t *testing.T) {
	isolateTUIConfig(t)
	if _, err := ResolveTUIGateway("http://127.0.0.1:10178", true); err != nil {
		t.Fatal(err)
	}
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")

	m := compressTUI(t, "http://127.0.0.1:10178")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	m = runProbe(t, m, cmd)
	m = pressEnter(t, m)
	if !strings.Contains(m.agentBaseURL, "/bili/") {
		t.Fatalf("agentBaseURL = %q, expected the proxy", m.agentBaseURL)
	}

	body, ok := readTUIGatewayFile(t)
	if !ok {
		t.Fatal("tui-gateway was never written")
	}
	if strings.Contains(body, "/bili/") {
		t.Fatalf("tui-gateway carries the proxy URL: %q", body)
	}
	if strings.TrimSpace(body) != "http://127.0.0.1:10178" {
		t.Fatalf("tui-gateway = %q", body)
	}
}

// TestConfirmWritesAgentBaseURL proves the only write-side change: the apply
// call carries agentBaseURL, not gw.BaseURL.
func TestConfirmWritesAgentBaseURL(t *testing.T) {
	isolateTUIConfig(t)
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")

	var got ApplyOptions
	fakeAgent := Agent{
		ID:       "fake",
		Name:     "Fake",
		Desc:     "test agent",
		Detect:   func() (string, bool) { return "", true },
		Current:  func() (string, string) { return "", "" },
		ConfigAt: func() string { return filepath.Join(t.TempDir(), "fake.json") },
		Apply: func(opts ApplyOptions) (*ApplyResult, error) {
			got = opts
			return &ApplyResult{Path: "fake", Content: "base_url = " + opts.GatewayURL}, nil
		},
	}

	m := compressTUI(t, "http://127.0.0.1:10178")
	m.agents = []Agent{fakeAgent}
	m.statuses = []AgentStatus{{Installed: true, Version: "1.0.0"}}

	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	m = runProbe(t, m, cmd)
	m = pressEnter(t, m)
	if m.st != stConfirm {
		t.Fatalf("stage = %v", m.st)
	}

	next, applyC := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	if m.st != stApplying {
		t.Fatalf("stage = %v, want stApplying", m.st)
	}
	if applyC == nil {
		t.Fatal("confirm returned no apply command")
	}
	m = feed(t, m, applyC())
	if m.st != stDone {
		t.Fatalf("stage = %v, want stDone (err=%v)", m.st, m.err)
	}

	want := reuse.URL + "/bili/http://127.0.0.1:10178"
	if got.GatewayURL != want {
		t.Fatalf("ApplyOptions.GatewayURL = %q, want %q", got.GatewayURL, want)
	}
	if !strings.Contains(m.res.Content, want) {
		t.Fatalf("apply result does not carry the proxy base: %q", m.res.Content)
	}
}

// TestConfirmDirectWhenAbsent proves the same write path stays direct when
// nothing is deployed.
func TestConfirmDirectWhenAbsent(t *testing.T) {
	isolateTUIConfig(t)
	useOrigins(t, "", "")
	oldLook := lookPathFn
	lookPathFn = func(string) (string, error) { return "", os.ErrNotExist }
	t.Cleanup(func() { lookPathFn = oldLook })

	var got ApplyOptions
	fakeAgent := Agent{
		ID:       "fake",
		Name:     "Fake",
		Desc:     "test agent",
		Detect:   func() (string, bool) { return "", true },
		Current:  func() (string, string) { return "", "" },
		ConfigAt: func() string { return filepath.Join(t.TempDir(), "fake.json") },
		Apply: func(opts ApplyOptions) (*ApplyResult, error) {
			got = opts
			return &ApplyResult{Path: "fake"}, nil
		},
	}

	m := compressTUI(t, "http://127.0.0.1:10178")
	m.agents = []Agent{fakeAgent}
	m.statuses = []AgentStatus{{Installed: true, Version: "1.0.0"}}

	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	m = runProbe(t, m, cmd)
	m = pressEnter(t, m)
	next, applyC := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	m = feed(t, m, applyC())

	if got.GatewayURL != "http://127.0.0.1:10178" {
		t.Fatalf("GatewayURL = %q, want the direct gateway", got.GatewayURL)
	}
}

// TestProbeCompressWithinFallsBack proves the TUI's bounded probe returns
// absent rather than hanging when the budget is exhausted.
func TestProbeCompressWithinFallsBack(t *testing.T) {
	i18n.SetLang("en")
	useOrigins(t, "http://10.255.255.1:9", "http://10.255.255.1:9") // unroutable, black-holed
	st := ProbeCompressWithin(1)
	if st.Mode != compressModeAbsent {
		t.Fatalf("mode = %q, want absent under a 1ns budget", st.Mode)
	}
}

// TestCompressStageOwnWindowRefreshWarning proves the owned-instance window
// refresh runs as a command and that a failure is a one-line warning: Enter
// still advances to the confirm stage.
func TestCompressStageOwnWindowRefreshWarning(t *testing.T) {
	isolateTUIConfig(t)
	setLang(t, "en")
	own := fakeBili(t, "0.1.220")
	useOrigins(t, "", own.URL)

	oldRefresh := refreshWindowFn
	t.Cleanup(func() { refreshWindowFn = oldRefresh })
	refreshWindowFn = func(string) (bool, int, error) {
		return false, 0, errors.New("gateway unreachable")
	}

	m := compressTUI(t, "http://127.0.0.1:10178")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	if m.st != stCompress {
		t.Fatalf("stage = %v", m.st)
	}
	// The probe first, then the window refresh it schedules.
	if cmd == nil {
		t.Fatal("own mode did not schedule the window refresh")
	}
	nextModel, refreshCmd := m.Update(cmd())
	m = nextModel.(*tui)
	if refreshCmd == nil {
		t.Fatal("probe did not schedule the window refresh")
	}
	m = feed(t, m, refreshCmd())
	if m.compress.Mode != compressModeOwn {
		t.Fatalf("mode = %q", m.compress.Mode)
	}
	if m.windowErr == nil {
		t.Fatal("refresh error not recorded")
	}
	view := m.View().Content
	if !strings.Contains(view, "refresh failed") {
		t.Fatalf("warning not shown:\n%s", view)
	}

	m = pressEnter(t, m)
	if m.st != stConfirm {
		t.Fatalf("stage = %v, a refresh failure must not block", m.st)
	}
}

// TestCompressStageOwnWindowRefreshShowsDeclared proves a successful refresh
// reports the recorded window.
func TestCompressStageOwnWindowRefreshShowsDeclared(t *testing.T) {
	isolateTUIConfig(t)
	setLang(t, "en")
	own := fakeBili(t, "0.1.220")
	useOrigins(t, "", own.URL)

	oldRefresh := refreshWindowFn
	t.Cleanup(func() { refreshWindowFn = oldRefresh })
	refreshWindowFn = func(string) (bool, int, error) { return true, 131072, nil }

	m := compressTUI(t, "http://127.0.0.1:10178")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(*tui)
	if cmd == nil {
		t.Fatal("own mode did not schedule the refresh")
	}
	// Drive the probe command, then the refresh command it returns.
	nextModel, refreshCmd := m.Update(cmd())
	m = nextModel.(*tui)
	if refreshCmd == nil {
		t.Fatal("probe did not schedule the window refresh")
	}
	m = feed(t, m, refreshCmd())
	if m.windowErr != nil {
		t.Fatalf("unexpected error: %v", m.windowErr)
	}
	if !strings.Contains(m.View().Content, "declared 131072") {
		t.Fatalf("declared window not shown:\n%s", m.View().Content)
	}
}
