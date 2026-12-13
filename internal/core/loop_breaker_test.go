package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRoundHash_SameCallsSameHash(t *testing.T) {
	calls := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go build"}`}},
	}
	h1 := roundHash(calls)
	h2 := roundHash(calls)
	if h1 != h2 {
		t.Errorf("same calls produced different hashes: %s vs %s", h1, h2)
	}
}

func TestRoundHash_DifferentArgsDifferentHash(t *testing.T) {
	c1 := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go build"}`}},
	}
	c2 := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go test"}`}},
	}
	if roundHash(c1) == roundHash(c2) {
		t.Error("different arguments produced same hash")
	}
}

func TestRoundHash_KeyOrderInsensitive(t *testing.T) {
	c1 := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"a":"1","b":"2"}`}},
	}
	c2 := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"b":"2","a":"1"}`}},
	}
	if roundHash(c1) != roundHash(c2) {
		t.Errorf("key order difference should not change hash: %s vs %s", roundHash(c1), roundHash(c2))
	}
}

func TestRoundHash_CallOrderInsensitive(t *testing.T) {
	c1 := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"ls"}`}},
		{ID: "2", Type: "function", Function: ToolCallFunction{Name: "read", Arguments: `{"path":"main.go"}`}},
	}
	c2 := []ToolCall{
		{ID: "2", Type: "function", Function: ToolCallFunction{Name: "read", Arguments: `{"path":"main.go"}`}},
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"ls"}`}},
	}
	if roundHash(c1) != roundHash(c2) {
		t.Errorf("call order difference should not change hash: %s vs %s", roundHash(c1), roundHash(c2))
	}
}

func TestNormalizeJSON(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{`{"b":2,"a":1}`, `{"a":1,"b":2}`},
		{`{"a":{"z":1,"y":2}}`, `{"a":{"y":2,"z":1}}`},
		{`not json`, `not json`},
		{``, ``},
	}
	for _, tt := range tests {
		got := normalizeJSON(tt.in)
		if got != tt.want {
			t.Errorf("normalizeJSON(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestExtractToolCalls(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "", ToolCalls: []ToolCall{
			{ID: "1", Function: ToolCallFunction{Name: "bash", Arguments: "{}"}},
		}},
	}
	calls := extractToolCalls(msgs)
	if len(calls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(calls))
	}
	if calls[0].Function.Name != "bash" {
		t.Errorf("expected bash, got %s", calls[0].Function.Name)
	}
}

func TestExtractToolCalls_NoToolCalls(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi there"},
	}
	calls := extractToolCalls(msgs)
	if len(calls) != 0 {
		t.Errorf("expected 0 tool calls, got %d", len(calls))
	}
}

func TestSessionKey_ExplicitHeader(t *testing.T) {
	req := &ChatRequest{
		Headers:  map[string]string{"X-Opencode-Session": "sess-123"},
		Messages: []Message{{Role: "user", Content: "hello"}},
	}
	key := sessionKey(req)
	if key != "h:sess-123" {
		t.Errorf("expected h:sess-123, got %s", key)
	}
}

func TestSessionKey_FeatureHash(t *testing.T) {
	req := &ChatRequest{
		Client:   "Claude Code",
		Tools:    json.RawMessage(`[{"type":"function","function":{"name":"bash"}}]`),
		Messages: []Message{{Role: "user", Content: "fix the bug in main.go"}},
	}
	key := sessionKey(req)
	if !strings.HasPrefix(key, "f:") {
		t.Errorf("expected feature hash key, got %s", key)
	}
	// Same inputs should produce same key.
	key2 := sessionKey(req)
	if key != key2 {
		t.Errorf("same inputs produced different keys: %s vs %s", key, key2)
	}
}

func TestSessionKey_EmptyWhenNoIdentity(t *testing.T) {
	req := &ChatRequest{
		Messages: []Message{{Role: "user", Content: "hello"}},
	}
	key := sessionKey(req)
	if key != "" {
		t.Errorf("expected empty key, got %s", key)
	}
}

func TestJudgeBreaker_FourSameToolCallsTripped(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	calls := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go build"}`}},
	}

	// Build 4 requests with the same tool call pattern.
	for i := 0; i < 3; i++ {
		req := &ChatRequest{
			SessionKey: "test-session-1",
			Messages: []Message{
				{Role: "user", Content: "fix it"},
				{Role: "assistant", Content: "", ToolCalls: calls},
				{Role: "tool", Content: "error", ToolCallID: "1"},
			},
		}
		result, synth := JudgeBreaker(req)
		if result.Tripped {
			t.Fatalf("request %d should not be tripped yet", i+1)
		}
		if synth != nil {
			t.Fatalf("request %d should not have synthetic response", i+1)
		}
	}

	// 4th request should trip.
	req := &ChatRequest{
		SessionKey: "test-session-1",
		Messages: []Message{
			{Role: "user", Content: "fix it"},
			{Role: "assistant", Content: "", ToolCalls: calls},
			{Role: "tool", Content: "error", ToolCallID: "1"},
		},
	}
	result, synth := JudgeBreaker(req)
	if !result.Tripped {
		t.Fatal("4th request should be tripped")
	}
	if result.Reason != "loop" {
		t.Errorf("expected reason 'loop', got %s", result.Reason)
	}
	if synth == nil {
		t.Fatal("expected synthetic response")
	}
	if len(synth.Choices) == 0 {
		t.Fatal("synthetic response has no choices")
	}
	if synth.Choices[0].Message.Content == "" {
		t.Fatal("synthetic response has empty content")
	}
	if !strings.Contains(synth.Choices[0].Message.Content, "XYLEM_LOOP_BREAKER") {
		t.Error("synthetic response missing breaker marker")
	}
	if synth.Choices[0].FinishReason != "stop" {
		t.Errorf("expected finish_reason=stop, got %s", synth.Choices[0].FinishReason)
	}
}

func TestJudgeBreaker_DifferentArgsNotTripped(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	// 4 requests with different arguments each time.
	for i := 0; i < 4; i++ {
		calls := []ToolCall{
			{ID: "1", Type: "function", Function: ToolCallFunction{
				Name:      "bash",
				Arguments: `{"command":"echo ` + string(rune('0'+i)) + `"}`,
			}},
		}
		req := &ChatRequest{
			SessionKey: "test-session-2",
			Messages: []Message{
				{Role: "user", Content: "do something"},
				{Role: "assistant", Content: "", ToolCalls: calls},
				{Role: "tool", Content: "ok", ToolCallID: "1"},
			},
		}
		result, synth := JudgeBreaker(req)
		if result.Tripped {
			t.Fatalf("request %d should not be tripped (different args)", i+1)
		}
		if synth != nil {
			t.Fatalf("request %d should not have synthetic response", i+1)
		}
	}
}

func TestJudgeBreaker_NoToolCallsNeverTripped(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	// 10 plain conversation requests should never trip.
	for i := 0; i < 10; i++ {
		req := &ChatRequest{
			SessionKey: "test-session-3",
			Messages: []Message{
				{Role: "user", Content: "hello"},
				{Role: "assistant", Content: "hi"},
			},
		}
		result, synth := JudgeBreaker(req)
		if result.Tripped {
			t.Fatalf("plain conversation request %d should not be tripped", i+1)
		}
		if synth != nil {
			t.Fatalf("plain conversation request %d should not have synthetic response", i+1)
		}
	}
}

func TestJudgeBreaker_BreakerOffSkips(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	calls := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go build"}`}},
	}

	// 4 requests with BreakerOff=true should never trip.
	for i := 0; i < 5; i++ {
		req := &ChatRequest{
			SessionKey: "test-session-4",
			BreakerOff: true,
			Messages: []Message{
				{Role: "user", Content: "fix it"},
				{Role: "assistant", Content: "", ToolCalls: calls},
				{Role: "tool", Content: "error", ToolCallID: "1"},
			},
		}
		result, synth := JudgeBreaker(req)
		if result.Tripped {
			t.Fatalf("request %d with BreakerOff should not be tripped", i+1)
		}
		if synth != nil {
			t.Fatalf("request %d with BreakerOff should not have synthetic response", i+1)
		}
	}
}

func TestJudgeBreaker_NoSessionKeyNotJudged(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	calls := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go build"}`}},
	}

	// Without session key, should never trip.
	for i := 0; i < 5; i++ {
		req := &ChatRequest{
			Messages: []Message{
				{Role: "user", Content: "fix it"},
				{Role: "assistant", Content: "", ToolCalls: calls},
				{Role: "tool", Content: "error", ToolCallID: "1"},
			},
		}
		result, synth := JudgeBreaker(req)
		if result.Tripped {
			t.Fatalf("request without session key %d should not be tripped", i+1)
		}
		if synth != nil {
			t.Fatalf("request without session key %d should not have synthetic response", i+1)
		}
	}
}

func TestJudgeBreaker_SignatureChangeResetsCount(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	// 3 same, then 1 different, then 3 same again → should not trip.
	sameCalls := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go build"}`}},
	}
	diffCalls := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go test"}`}},
	}

	for i := 0; i < 3; i++ {
		req := &ChatRequest{
			SessionKey: "test-session-5",
			Messages: []Message{
				{Role: "user", Content: "fix it"},
				{Role: "assistant", Content: "", ToolCalls: sameCalls},
			},
		}
		JudgeBreaker(req)
	}

	// Different call resets count.
	req := &ChatRequest{
		SessionKey: "test-session-5",
		Messages: []Message{
			{Role: "user", Content: "fix it"},
			{Role: "assistant", Content: "", ToolCalls: diffCalls},
		},
	}
	result, _ := JudgeBreaker(req)
	if result.Tripped {
		t.Fatal("different call should reset count, not trip")
	}

	// 3 more same calls (after the reset) should not trip.
	for i := 0; i < 3; i++ {
		req := &ChatRequest{
			SessionKey: "test-session-5",
			Messages: []Message{
				{Role: "user", Content: "fix it"},
				{Role: "assistant", Content: "", ToolCalls: sameCalls},
			},
		}
		result, _ := JudgeBreaker(req)
		if result.Tripped {
			t.Fatalf("after reset, request %d should not trip yet", i+1)
		}
	}
}

func TestJudgeBreaker_DisabledConfig(t *testing.T) {
	ResetBreaker()
	defer func() {
		SetBreakerConfig(defaultBreakerConfig())
		ResetBreaker()
	}()

	SetBreakerConfig(breakerConfig{Enabled: false, Threshold: 4})

	calls := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go build"}`}},
	}

	for i := 0; i < 5; i++ {
		req := &ChatRequest{
			SessionKey: "test-session-6",
			Messages: []Message{
				{Role: "user", Content: "fix it"},
				{Role: "assistant", Content: "", ToolCalls: calls},
			},
		}
		result, synth := JudgeBreaker(req)
		if result.Tripped {
			t.Fatalf("disabled breaker should not trip, request %d", i+1)
		}
		if synth != nil {
			t.Fatalf("disabled breaker should not return synthetic response, request %d", i+1)
		}
	}
}

func TestSyntheticResponse_Format(t *testing.T) {
	resp := syntheticResponse()
	if resp.ID != "breaker-loop" {
		t.Errorf("expected ID 'breaker-loop', got %s", resp.ID)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(resp.Choices))
	}
	if resp.Choices[0].Message.Role != "assistant" {
		t.Errorf("expected role 'assistant', got %s", resp.Choices[0].Message.Role)
	}
	if resp.Choices[0].FinishReason != "stop" {
		t.Errorf("expected finish_reason 'stop', got %s", resp.Choices[0].FinishReason)
	}
	if !strings.Contains(resp.Choices[0].Message.Content, "not by the model") {
		t.Error("synthetic response must state it was produced by the gateway")
	}
}

func TestBreakerStatsRecording(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()
	resetStatsForTest()
	defer resetStatsForTest()

	calls := []ToolCall{
		{ID: "1", Type: "function", Function: ToolCallFunction{Name: "bash", Arguments: `{"command":"go build"}`}},
	}

	// Send 4 requests to trip the breaker.
	for i := 0; i < 4; i++ {
		req := &ChatRequest{
			SessionKey: "stats-test-session",
			Source:     "openai",
			Client:     "Claude Code",
			Messages: []Message{
				{Role: "user", Content: "fix it"},
				{Role: "assistant", Content: "", ToolCalls: calls},
				{Role: "tool", Content: "error", ToolCallID: "1"},
			},
		}
		result, synth := JudgeBreaker(req)
		if result.Tripped {
			req.Breaker = result.Reason
			RecordRequest(req, synth, nil, 0)
		}
	}

	// Check that the last recorded request has breaker field set.
	s := GetStats()
	found := false
	for _, r := range s.Recent {
		if r.Breaker == "loop" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected at least one recent request with breaker='loop'")
	}
}

// breakerTestRequest builds the request the tests below repeat: one tool call,
// one session, so every round has the same signature.
func breakerTestRequest(session string) *ChatRequest {
	return &ChatRequest{
		SessionKey: session,
		Messages: []Message{
			{Role: "user", Content: "fix it"},
			{Role: "assistant", Content: "", ToolCalls: []ToolCall{
				{ID: "1", Type: "function", Function: ToolCallFunction{
					Name: "bash", Arguments: `{"command":"go build"}`,
				}},
			}},
			{Role: "tool", Content: "error", ToolCallID: "1"},
		},
	}
}

// TestJudgeBreaker_DisabledByEnv covers the deployment switch: with
// XYLEM_BREAKER_ENABLED set to an off value the breaker passes everything
// through, without any client change and without touching the config.
func TestJudgeBreaker_DisabledByEnv(t *testing.T) {
	for _, v := range []string{"0", "false", "FALSE", "off", " no "} {
		t.Run(strings.TrimSpace(v), func(t *testing.T) {
			ResetBreaker()
			defer ResetBreaker()
			t.Setenv(BreakerEnabledEnv, v)

			for i := 0; i < 5; i++ {
				res, synth := JudgeBreaker(breakerTestRequest("env-off-session"))
				if res.Tripped || synth != nil {
					t.Fatalf("XYLEM_BREAKER_ENABLED=%q: request %d was intercepted", v, i+1)
				}
			}
		})
	}
}

// TestJudgeBreaker_DefaultOnWithEnv keeps the default: an unset or truthy
// switch must not change the built-in behavior.
func TestJudgeBreaker_DefaultOnWithEnv(t *testing.T) {
	for _, v := range []string{"", "1", "true", "yes"} {
		t.Run("env="+v, func(t *testing.T) {
			ResetBreaker()
			defer ResetBreaker()
			t.Setenv(BreakerEnabledEnv, v)

			tripped := false
			for i := 0; i < 4; i++ {
				if res, _ := JudgeBreaker(breakerTestRequest("env-on-session")); res.Tripped {
					tripped = true
					break
				}
			}
			if !tripped {
				t.Fatalf("XYLEM_BREAKER_ENABLED=%q: 4 identical rounds did not trip the breaker", v)
			}
		})
	}
}

// TestJudgeBreaker_Cooldown covers the two halves of the cooldown rule: while
// it lasts every round is intercepted, and once it expires exactly one request
// is let through before the window starts counting again.
func TestJudgeBreaker_Cooldown(t *testing.T) {
	ResetBreaker()
	defer func() {
		SetBreakerConfig(defaultBreakerConfig())
		ResetBreaker()
	}()

	cfg := defaultBreakerConfig()
	cfg.Cooldown = time.Hour
	SetBreakerConfig(cfg)

	for i := 0; i < 4; i++ {
		JudgeBreaker(breakerTestRequest("cooldown-session"))
	}

	// Inside the cooldown: intercepted every time, whatever the signature.
	for i := 0; i < 3; i++ {
		res, synth := JudgeBreaker(breakerTestRequest("cooldown-session"))
		if !res.Tripped || synth == nil {
			t.Fatalf("round %d inside the cooldown was not intercepted", i+1)
		}
	}

	// Expire the cooldown rather than sleeping an hour.
	breaker.mu.Lock()
	state := breaker.sessions["s:cooldown-session"]
	breaker.mu.Unlock()
	if state == nil {
		t.Fatal("no session state recorded for the tripped session")
	}
	state.mu.Lock()
	state.trippedAt = time.Now().Add(-2 * time.Hour)
	state.mu.Unlock()

	// First round after the cooldown is let through.
	if res, _ := JudgeBreaker(breakerTestRequest("cooldown-session")); res.Tripped {
		t.Fatal("the first request after the cooldown must be let through")
	}
	// The window restarts after the one pass: two more identical rounds are
	// allowed (counts 2 and 3) and the next one is the 4th, which trips again.
	for i := 0; i < 2; i++ {
		if res, _ := JudgeBreaker(breakerTestRequest("cooldown-session")); res.Tripped {
			t.Fatalf("round %d after the cooldown tripped early", i+1)
		}
	}
	if res, _ := JudgeBreaker(breakerTestRequest("cooldown-session")); !res.Tripped {
		t.Fatal("the window after the cooldown did not trip again")
	}
}

// TestCleanup_RemovesOnlyIdleSessions verifies the idle sweep: a session that
// has not been seen within the idle window is dropped, a fresh one is kept.
func TestCleanup_RemovesOnlyIdleSessions(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	fresh := breaker.getOrCreate("h:fresh")
	stale := breaker.getOrCreate("h:stale")
	stale.mu.Lock()
	stale.lastSeen = time.Now().Add(-time.Hour)
	stale.mu.Unlock()

	breaker.cleanup()

	breaker.mu.Lock()
	defer breaker.mu.Unlock()
	if breaker.sessions["h:fresh"] != fresh {
		t.Error("a session seen just now was removed")
	}
	if _, ok := breaker.sessions["h:stale"]; ok {
		t.Error("an idle session was not removed")
	}
}

// TestCleanup_KeepsReplacedEntry covers the delete side of the cleanup race:
// cleanup may only remove the pointer it judged idle. A state created for the
// same key in the meantime must survive, otherwise the next Judge counts into
// an orphan.
func TestCleanup_KeepsReplacedEntry(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	stale := breaker.getOrCreate("h:raced")
	stale.mu.Lock()
	stale.lastSeen = time.Now().Add(-time.Hour)
	stale.mu.Unlock()

	replacement := &sessionState{lastSeen: time.Now()}
	breaker.mu.Lock()
	breaker.sessions["h:raced"] = replacement
	breaker.mu.Unlock()

	breaker.removeIfSame("h:raced", stale)

	breaker.mu.Lock()
	defer breaker.mu.Unlock()
	if breaker.sessions["h:raced"] != replacement {
		t.Fatal("removeIfSame deleted an entry that had been replaced")
	}
}

// TestLockCurrent_DiscardsRemovedState reproduces the getOrCreate/cleanup
// interleaving: a Judge that resolved the state before cleanup removed it must
// not keep updating it. lockCurrent recognises the removal and hands back the
// state the map holds.
func TestLockCurrent_DiscardsRemovedState(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	orphan := breaker.getOrCreate("h:removed")
	orphan.mu.Lock()
	orphan.lastSeen = time.Now().Add(-time.Hour)
	orphan.mu.Unlock()

	breaker.cleanup() // drops the idle entry

	state := breaker.lockCurrent("h:removed")
	defer state.mu.Unlock()
	if state == orphan {
		t.Fatal("lockCurrent returned the removed state: updates to it would be lost")
	}
	breaker.mu.Lock()
	current := breaker.sessions["h:removed"]
	breaker.mu.Unlock()
	if current != state {
		t.Fatal("lockCurrent returned a state that is not the current map entry")
	}
}

// TestSessionKey_FeatureHashAcrossRequests verifies level 2 of the fallback is
// stable for a client that sends no session header: the same client, tools and
// first user message produce the same key on every request.
func TestSessionKey_FeatureHashAcrossRequests(t *testing.T) {
	newReq := func() *ChatRequest {
		return &ChatRequest{
			Client: "Claude Code",
			Tools:  json.RawMessage(`[{"type":"function","function":{"name":"bash"}}]`),
			Messages: []Message{
				{Role: "user", Content: "fix the bug in main.go"},
				{Role: "assistant", Content: "working on it"},
			},
		}
	}
	first := sessionKey(newReq())
	if !strings.HasPrefix(first, "f:") {
		t.Fatalf("expected a feature-hash key, got %q", first)
	}
	if second := sessionKey(newReq()); second != first {
		t.Errorf("feature hash changed between requests: %q vs %q", first, second)
	}
}

// TestJudgeBreaker_FeatureHashSessionTrips proves the feature hash really is
// one session: without any session header, 4 identical rounds from the same
// client trip the breaker.
func TestJudgeBreaker_FeatureHashSessionTrips(t *testing.T) {
	ResetBreaker()
	defer ResetBreaker()

	newReq := func() *ChatRequest {
		return &ChatRequest{
			Client: "Claude Code",
			Tools:  json.RawMessage(`[{"type":"function","function":{"name":"bash"}}]`),
			Messages: []Message{
				{Role: "user", Content: "fix the bug in main.go"},
				{Role: "assistant", Content: "", ToolCalls: []ToolCall{
					{ID: "1", Type: "function", Function: ToolCallFunction{
						Name: "bash", Arguments: `{"command":"go build"}`,
					}},
				}},
			},
		}
	}

	for i := 0; i < 3; i++ {
		if res, _ := JudgeBreaker(newReq()); res.Tripped {
			t.Fatalf("round %d tripped early", i+1)
		}
	}
	if res, synth := JudgeBreaker(newReq()); !res.Tripped || synth == nil {
		t.Fatal("4th round of the same feature-hash session was not intercepted")
	}
}
