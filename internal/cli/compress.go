// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// billion-context ("bili") is an external Node runtime, not part of this
// binary. The gateway only ever *probes* it: the shared user-zone daemon on
// 8787 is owned by the person running it and is never restarted or rewritten
// here, and the instance xylem may start later gets its own port and config.
//
// This file is the read-only half: detect what is deployed and derive the base
// URL an agent should be pointed at. Deployment lives elsewhere.

const (
	// biliHealthPath is the proxy's health endpoint (also usable over the
	// /bili/ tunnel to prove loopback forwarding works).
	biliHealthPath = "/__bili/health"

	compressModeReuse  = "reuse"  // the shared 8787 instance is already running
	compressModeOwn    = "own"    // the xylem-owned instance is running
	compressModeAbsent = "absent" // nothing reachable on either port
)

var (
	// Both origins are variables so tests can point the probe at httptest
	// servers. Production code must not reassign them.
	biliReuseOrigin = "http://127.0.0.1:8787"
	biliOwnOrigin   = "http://127.0.0.1:18790"

	// biliHTTPClient bounds the probe; a health check must never stall the TUI
	// or `xylem bili status`.
	biliHTTPClient = &http.Client{Timeout: 700 * time.Millisecond}
)

// biliRuntimeHint is the one-line advice shown when nothing is deployed.
// i18n keys are deliberately not used yet: the TUI slice adds them together
// with the stage that displays this text.
const (
	biliHintNoBili = "未找到 bili：上下文压缩需要先安装 billion-context（npm i -g billion-context，Node ≥ 20）"
	biliHintNoNode = "未找到 node：billion-context 需要 Node ≥ 20"
)

// BiliReuseOrigin is the shared user-zone daemon's origin.
func BiliReuseOrigin() string { return biliReuseOrigin }

// BiliOwnOrigin is the origin of the instance xylem would start itself.
func BiliOwnOrigin() string { return biliOwnOrigin }

// CompressStatus is the result of one probe: which bili the agents should go
// through, where it listens, and whether the runtime needed to deploy one is
// present.
type CompressStatus struct {
	Mode        string // reuse | own | absent
	Origin      string // "" when absent
	Version     string // "" when unknown
	RuntimeOK   bool   // bili and node are both on PATH
	RuntimeHint string // one line to show when Mode == absent
}

// Enabled reports whether agents should be pointed at bili.
func (s CompressStatus) Enabled() bool {
	return s.Mode == compressModeReuse || s.Mode == compressModeOwn
}

// BiliProbe asks one origin for its version. Any transport error, timeout or
// non-200 answer means "not there": the caller falls through to the next
// origin instead of failing.
func BiliProbe(base string, timeout time.Duration) (version string, ok bool) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return "", false
	}
	client := biliHTTPClient
	if timeout > 0 {
		client = &http.Client{Timeout: timeout}
	}
	resp, err := client.Get(base + biliHealthPath)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var payload struct {
		OK      *bool  `json:"ok"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		// A health endpoint that answers 200 without JSON still proves the
		// proxy is listening; only the version stays unknown.
		return "", true
	}
	if payload.OK != nil && !*payload.OK {
		return "", false
	}
	return strings.TrimSpace(payload.Version), true
}

// ProbeCompress checks the shared instance first, then the xylem-owned one.
// Reuse wins: pointing agents at a daemon that is already running costs
// nothing and avoids a second Node process.
func ProbeCompress() CompressStatus {
	if v, ok := BiliProbe(biliReuseOrigin, 0); ok {
		return CompressStatus{Mode: compressModeReuse, Origin: biliReuseOrigin, Version: v, RuntimeOK: true}
	}
	if v, ok := BiliProbe(biliOwnOrigin, 0); ok {
		return CompressStatus{Mode: compressModeOwn, Origin: biliOwnOrigin, Version: v, RuntimeOK: true}
	}
	st := CompressStatus{Mode: compressModeAbsent}
	hasBili := lookPathOK("bili")
	hasNode := lookPathOK("node")
	st.RuntimeOK = hasBili && hasNode
	switch {
	case !hasBili && !hasNode:
		st.RuntimeHint = biliHintNoBili + "；" + biliHintNoNode
	case !hasBili:
		st.RuntimeHint = biliHintNoBili
	case !hasNode:
		st.RuntimeHint = biliHintNoNode
	}
	return st
}

// lookPathFn is exec.LookPath behind a variable: tests simulate a machine that
// has the runtime without touching PATH, and the service unit renderer uses the
// same lookup so the ExecStart path is the binary that will actually run.
var lookPathFn = exec.LookPath

// lookPathOK reports whether name resolves on PATH.
func lookPathOK(name string) bool {
	_, err := lookPathFn(name)
	return err == nil
}

// ProbeCompressWithin is ProbeCompress with a hard deadline. ProbeCompress
// itself bounds each origin at 700ms, so two unreachable-but-not-refusing
// origins could take 1.4s; the TUI cannot spend that inside a key handler and
// falls back to "absent" instead.
func ProbeCompressWithin(budget time.Duration) CompressStatus {
	done := make(chan CompressStatus, 1)
	go func() { done <- ProbeCompress() }()
	select {
	case st := <-done:
		return st
	case <-time.After(budget):
		return CompressStatus{Mode: compressModeAbsent}
	}
}

// ProxyGatewayURL returns the base URL an agent should carry. It only
// prepends the proxy origin and the /bili/ prefix: whether the caller's URL
// ends in /v1 is the agent's own convention (Claude Code has none, the other
// four append it), so this function never adds or strips that suffix.
func ProxyGatewayURL(compress CompressStatus, gateway string) string {
	if !compress.Enabled() || compress.Origin == "" {
		return gateway
	}
	return strings.TrimRight(compress.Origin, "/") + "/bili/" + strings.TrimRight(gateway, "/")
}
