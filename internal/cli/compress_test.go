// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eomecon/xylem/internal/i18n"
)

// fakeBili starts a health endpoint that answers like the real proxy.
func fakeBili(t *testing.T, version string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != biliHealthPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true,"version":"` + version + `"}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// useOrigins points the probe at two temporary servers. An empty string means
// "nothing listens here": a closed port of the test server.
func useOrigins(t *testing.T, reuse, own string) {
	t.Helper()
	oldReuse, oldOwn := biliReuseOrigin, biliOwnOrigin
	t.Cleanup(func() { biliReuseOrigin, biliOwnOrigin = oldReuse, oldOwn })
	if reuse == "" {
		reuse = deadOrigin(t)
	}
	if own == "" {
		own = deadOrigin(t)
	}
	biliReuseOrigin, biliOwnOrigin = reuse, own
}

// deadOrigin returns an origin with nothing listening on it.
func deadOrigin(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	return url
}

func TestProbeCompressReuse(t *testing.T) {
	reuse := fakeBili(t, "0.1.219")
	own := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, own.URL)

	st := ProbeCompress()
	if st.Mode != compressModeReuse {
		t.Fatalf("Mode = %q, want reuse", st.Mode)
	}
	if st.Origin != reuse.URL {
		t.Fatalf("Origin = %q, want %q", st.Origin, reuse.URL)
	}
	if st.Version != "0.1.219" {
		t.Fatalf("Version = %q", st.Version)
	}
	if !st.Enabled() {
		t.Fatalf("reuse should count as enabled")
	}
}

func TestProbeCompressOwn(t *testing.T) {
	own := fakeBili(t, "0.1.220")
	useOrigins(t, "", own.URL)

	st := ProbeCompress()
	if st.Mode != compressModeOwn {
		t.Fatalf("Mode = %q, want own", st.Mode)
	}
	if st.Origin != own.URL || st.Version != "0.1.220" {
		t.Fatalf("Origin/Version = %q/%q", st.Origin, st.Version)
	}
	if !st.Enabled() {
		t.Fatalf("own should count as enabled")
	}
}

func TestProbeCompressAbsent(t *testing.T) {
	useOrigins(t, "", "")

	st := ProbeCompress()
	if st.Mode != compressModeAbsent {
		t.Fatalf("Mode = %q, want absent", st.Mode)
	}
	if st.Origin != "" || st.Version != "" {
		t.Fatalf("absent must carry no origin/version, got %q/%q", st.Origin, st.Version)
	}
	if st.Enabled() {
		t.Fatalf("absent must not be enabled")
	}
	// The hint depends on what is installed on this machine; it must never
	// claim the runtime is fine while reporting absent-with-missing-runtime.
	if !st.RuntimeOK && st.RuntimeHint == "" {
		t.Fatalf("missing runtime with an empty hint")
	}
	if st.RuntimeOK && st.RuntimeHint != "" {
		t.Fatalf("present runtime should not carry a hint, got %q", st.RuntimeHint)
	}
}

// TestBiliProbeRejectsBadAnswers covers the three ways an origin can look
// alive but not be usable.
func TestBiliProbeRejectsBadAnswers(t *testing.T) {
	cases := []struct {
		name   string
		handle http.HandlerFunc
		wantOK bool
	}{
		{"not found", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, false},
		{"ok false", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"ok":false}`)) }, false},
		{"no body", func(w http.ResponseWriter, r *http.Request) {}, true},
	}
	for _, c := range cases {
		srv := httptest.NewServer(c.handle)
		_, ok := BiliProbe(srv.URL, 0)
		srv.Close()
		if ok != c.wantOK {
			t.Fatalf("%s: ok = %v, want %v", c.name, ok, c.wantOK)
		}
	}
	if _, ok := BiliProbe("", 0); ok {
		t.Fatalf("empty origin must not probe ok")
	}
}

// TestCompressProxyGatewayURL keeps the /v1 convention with the caller: Claude
// Code carries no suffix, the other four agents append it themselves.
func TestCompressProxyGatewayURL(t *testing.T) {
	reuse := CompressStatus{Mode: compressModeReuse, Origin: "http://127.0.0.1:8787"}
	own := CompressStatus{Mode: compressModeOwn, Origin: "http://127.0.0.1:18790"}
	absent := CompressStatus{Mode: compressModeAbsent}
	direct := "http://127.0.0.1:10178"

	cases := []struct {
		name string
		st   CompressStatus
		in   string
		want string
	}{
		{"claude via reuse", reuse, direct, "http://127.0.0.1:8787/bili/http://127.0.0.1:10178"},
		{"openai-style via reuse", reuse, direct + "/v1", "http://127.0.0.1:8787/bili/http://127.0.0.1:10178/v1"},
		{"claude via own", own, direct, "http://127.0.0.1:18790/bili/http://127.0.0.1:10178"},
		{"openai-style via own", own, direct + "/v1", "http://127.0.0.1:18790/bili/http://127.0.0.1:10178/v1"},
		{"trailing slash trimmed", reuse, direct + "/", "http://127.0.0.1:8787/bili/http://127.0.0.1:10178"},
		{"absent keeps gateway", absent, direct, direct},
		{"absent keeps /v1", absent, direct + "/v1", direct + "/v1"},
	}
	for _, c := range cases {
		if got := ProxyGatewayURL(c.st, c.in); got != c.want {
			t.Fatalf("%s: ProxyGatewayURL = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestRunBiliStatusOutput pins the compat lines and the two-port report
// `xylem bili status` prints. It goes through cliOut so the test never touches
// stdout directly.
func TestRunBiliStatusOutput(t *testing.T) {
	setLang(t, "en")
	isolateBiliHome(t)
	reuse := fakeBili(t, "0.1.219")
	useOrigins(t, reuse.URL, "")

	out := captureOut(t)
	if code := RunBiliStatus(""); code != 0 {
		t.Fatalf("RunBiliStatus = %d", code)
	}
	text := out.String()
	for _, want := range []string{
		"mode: " + compressModeReuse,
		"origin: " + reuse.URL,
		"version: 0.1.219",
		"shared: up 0.1.219 (127.0.0.1:8787)",
		"own: absent (127.0.0.1:18790)",
		"routing: reusing",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "hint:") {
		t.Fatalf("reuse must not print a runtime hint:\n%s", text)
	}
	if strings.Contains(text, "window:") {
		t.Fatalf("no config exists yet, so there is nothing to report a window in:\n%s", text)
	}
}

// TestRunBiliStatusReportsBothPorts is defect C: with reuse-first routing a
// running own instance used to be invisible. Both ports are reported, and
// routing still says reuse wins.
func TestRunBiliStatusReportsBothPorts(t *testing.T) {
	setLang(t, "en")
	isolateBiliHome(t)
	reuse := fakeBili(t, "0.1.219")
	own := fakeBili(t, "0.1.221")
	useOrigins(t, reuse.URL, own.URL)

	out := captureOut(t)
	if code := RunBiliStatus(""); code != 0 {
		t.Fatalf("RunBiliStatus = %d", code)
	}
	text := out.String()
	for _, want := range []string{
		"mode: " + compressModeReuse,
		"shared: up 0.1.219",
		"own: up 0.1.221",
		"routing: reusing the shared instance",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
}

// TestRunBiliStatusOwnOnlyRouting covers the case the old report did handle:
// only the owned instance answers, so routing names it.
func TestRunBiliStatusOwnOnlyRouting(t *testing.T) {
	setLang(t, "en")
	isolateBiliHome(t)
	own := fakeBili(t, "0.1.221")
	useOrigins(t, "", own.URL)

	out := captureOut(t)
	if code := RunBiliStatus(""); code != 0 {
		t.Fatalf("RunBiliStatus = %d", code)
	}
	text := out.String()
	for _, want := range []string{
		"shared: absent",
		"own: up 0.1.221",
		"routing: the xylem-owned instance",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
}

// TestRunBiliStatusShowsWindowDeclaration proves the status surfaces whether
// the owned config carries a window: a missing declaration is exactly the
// silent failure this issue is about.
func TestRunBiliStatusShowsWindowDeclaration(t *testing.T) {
	setLang(t, "en")
	isolateBiliHome(t)
	own := fakeBili(t, "0.1.221")
	useOrigins(t, "", own.URL)
	path := ownConfigFixture(t)

	out := captureOut(t)
	if code := RunBiliStatus(""); code != 0 {
		t.Fatalf("RunBiliStatus = %d", code)
	}
	if !strings.Contains(out.String(), "window: not declared") {
		t.Fatalf("missing window warning:\n%s", out.String())
	}

	if _, err := DeclareModelWindow(path, UpstreamOrigin(defaultBiliGatewayURL), AutoAlias, 131072, 0); err != nil {
		t.Fatal(err)
	}
	out = captureOut(t)
	if code := RunBiliStatus(""); code != 0 {
		t.Fatalf("RunBiliStatus = %d", code)
	}
	if !strings.Contains(out.String(), "window: providers["+UpstreamOrigin(defaultBiliGatewayURL)+"].models["+AutoAlias+"].context = 131072") {
		t.Fatalf("declared window not reported:\n%s", out.String())
	}
}

// TestRunBiliStatusAbsentHint proves the hint line appears when nothing is
// deployed. An empty PATH makes both lookups fail without depending on what
// this machine happens to have installed.
func TestRunBiliStatusAbsentHint(t *testing.T) {
	setLang(t, "en")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), ".config"))
	useOrigins(t, "", "")
	t.Setenv("PATH", "")
	oldLook := lookPathFn
	t.Cleanup(func() { lookPathFn = oldLook })
	lookPathFn = func(string) (string, error) { return "", errors.New("not found") }

	out := captureOut(t)
	if code := RunBiliStatus(""); code != 0 {
		t.Fatalf("RunBiliStatus = %d", code)
	}
	text := out.String()
	if !strings.Contains(text, "mode: "+compressModeAbsent) {
		t.Fatalf("missing absent mode:\n%s", text)
	}
	if !strings.Contains(text, "hint: ") {
		t.Fatalf("missing runtime hint:\n%s", text)
	}
	if !strings.Contains(text, "shared: absent") || !strings.Contains(text, "own: absent") {
		t.Fatalf("both ports must read as absent:\n%s", text)
	}
	if !strings.Contains(text, "routing: direct") {
		t.Fatalf("absent must route directly:\n%s", text)
	}
	if !strings.Contains(text, i18n.T("bili.status.unknown")) {
		t.Fatalf("absent origin/version must read as unknown:\n%s", text)
	}
}
