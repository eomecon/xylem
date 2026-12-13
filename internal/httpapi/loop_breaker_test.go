package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eomecon/xylem/internal/core"
)

// loopBodyRound returns the JSON body for a loop test request at the given round.
// Each round appends another tool-call/result pair, simulating a real loop where
// the conversation grows.
func loopBodyRound(round int) string {
	msgs := `[{"role":"user","content":"fix the build"}`
	for j := 0; j <= round; j++ {
		msgs += `,{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function",` +
			`"function":{"name":"bash","arguments":"{\"command\":\"go build ./...\"}"}}]}` +
			fmt.Sprintf(`,{"role":"tool","content":"exit code 1 round %d","tool_call_id":"call_1"}`, j)
	}
	msgs += `]`
	return `{"model":"auto","messages":` + msgs + `}`
}

// loopBody is the first round (round 0) for backward compatibility with tests
// that send a fixed body.
const loopBody = `{"model":"auto","messages":[` +
	`{"role":"user","content":"fix the build"},` +
	`{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function",` +
	`"function":{"name":"bash","arguments":"{\"command\":\"go build ./...\"}"}}]},` +
	`{"role":"tool","content":"exit code 1","tool_call_id":"call_1"}]}`

// loopMessagesRound returns messages for a loop test at the given round.
func loopMessagesRound(round int) []core.Message {
	msgs := []core.Message{
		{Role: "user", Content: "fix the build"},
	}
	for j := 0; j <= round; j++ {
		msgs = append(msgs,
			core.Message{Role: "assistant", Content: "", ToolCalls: []core.ToolCall{{
				ID:   "call_1",
				Type: "function",
				Function: core.ToolCallFunction{
					Name:      "bash",
					Arguments: `{"command":"go build ./..."}`,
				},
			}}},
			core.Message{Role: "tool", Content: fmt.Sprintf("exit code 1 round %d", j), ToolCallID: "call_1"},
		)
	}
	return msgs
}

// loopMessages is the first round (round 0) for backward compatibility.
func loopMessages() []core.Message {
	return loopMessagesRound(0)
}

// primeSession pushes a session to the edge of the breaker window with
// non-streaming judgments, so the next request is the one that trips. The
// streaming tests use it to keep their own assertions about the stream.
// Each round uses a growing messages array to simulate a real loop.
func primeSession(t *testing.T, session string, rounds int) {
	t.Helper()
	for i := 0; i < rounds; i++ {
		if res, _ := core.JudgeBreaker(&core.ChatRequest{
			Model:      "auto",
			SessionKey: session,
			Messages:   loopMessagesRound(i),
		}); res.Tripped {
			t.Fatalf("round %d tripped early", i+1)
		}
	}
}

// TestLoopBreaker_HTTPIntegration verifies the full HTTP flow: 4 identical
// tool-call requests over the real handler, and the 4th is intercepted with the
// synthetic response instead of reaching an upstream.
func TestLoopBreaker_HTTPIntegration(t *testing.T) {
	core.ResetBreaker()
	defer core.ResetBreaker()

	for i := 0; i < 4; i++ {
		body := loopBodyRound(i)
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Session-Id", "integration-test-session")
		req.RemoteAddr = "127.0.0.1:12345"

		w := httptest.NewRecorder()
		ChatCompletions(w, req)

		intercepted := strings.Contains(w.Body.String(), "XYLEM_LOOP_BREAKER")
		if i < 3 {
			if intercepted {
				t.Fatalf("request %d was intercepted, want pass-through: %s", i+1, w.Body.String())
			}
			continue
		}

		// 4th request: the breaker answers before any upstream is involved, so
		// this must be a complete 200 chat completion carrying the prompt.
		if w.Code != 200 {
			t.Fatalf("4th request: status = %d, want 200 (body: %s)", w.Code, w.Body.String())
		}
		if !intercepted {
			t.Fatalf("4th request was not intercepted: %s", w.Body.String())
		}
		var resp core.ChatResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("4th response is not a chat completion: %v (body: %s)", err, w.Body.String())
		}
		if len(resp.Choices) != 1 {
			t.Fatalf("4th response has %d choices, want 1: %s", len(resp.Choices), w.Body.String())
		}
		if resp.Choices[0].Message.Role != "assistant" {
			t.Errorf("breaker message role = %q, want assistant", resp.Choices[0].Message.Role)
		}
		if !strings.Contains(resp.Choices[0].Message.Content, "XYLEM_LOOP_BREAKER") {
			t.Errorf("breaker prompt missing from message content: %q", resp.Choices[0].Message.Content)
		}
	}
}

// TestLoopBreaker_BreakerOffHeader verifies X-Xylem-Breaker: off disables the breaker.
func TestLoopBreaker_BreakerOffHeader(t *testing.T) {
	core.ResetBreaker()
	defer core.ResetBreaker()

	// Send 5 requests with BreakerOff header — none should be intercepted.
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(loopBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Session-Id", "breaker-off-session")
		req.Header.Set("X-Xylem-Breaker", "off")
		req.RemoteAddr = "127.0.0.1:12345"

		w := httptest.NewRecorder()
		ChatCompletions(w, req)

		if strings.Contains(w.Body.String(), "XYLEM_LOOP_BREAKER") {
			t.Fatalf("request %d with BreakerOff should not be intercepted", i+1)
		}
	}
}

// TestLoopBreaker_SessionHeaderExtraction checks the header list the handlers
// share: any of the session headers identifies the session, and its value is
// what ends up in the breaker key.
func TestLoopBreaker_SessionHeaderExtraction(t *testing.T) {
	cases := []struct{ header, value string }{
		{"X-Session-Id", "sess-a"},
		{"X-Session-ID", "sess-b"}, // same header, other spelling
		{"X-Opencode-Session", "sess-c"},
		{"X-Conversation-Id", "sess-d"},
		{"X-Claude-Code-Session-Id", "sess-e"},
		{"X-Claude-Session-Id", "sess-f"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(loopBody))
		req.Header.Set(tc.header, tc.value)
		if got := extractSessionKey(req); got != tc.value {
			t.Errorf("extractSessionKey(%s) = %q, want %q", tc.header, got, tc.value)
		}
	}
	if got := extractSessionKey(httptest.NewRequest("POST", "/v1/chat/completions", nil)); got != "" {
		t.Errorf("extractSessionKey without session header = %q, want empty", got)
	}
}

// TestLoopBreaker_StreamIntercepted verifies the OpenAI streaming entry: a
// tripped request is replayed through streamFallback, so the client gets the
// breaker prompt as a normal SSE answer and a single terminator — not an
// upstream call.
func TestLoopBreaker_StreamIntercepted(t *testing.T) {
	core.ResetBreaker()
	defer core.ResetBreaker()

	primeSession(t, "stream-session", 3)

	req := &core.ChatRequest{
		Model:      "auto",
		Stream:     true,
		SessionKey: "stream-session",
		Messages:   loopMessagesRound(3),
	}
	w := httptest.NewRecorder()
	StreamChatCompletions(w, req)

	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200 (body: %s)", w.Code, body)
	}
	if !strings.Contains(body, "XYLEM_LOOP_BREAKER") {
		t.Fatalf("stream was not intercepted: %s", body)
	}
	if !strings.Contains(body, "data: ") {
		t.Fatalf("intercepted answer is not an SSE stream: %s", body)
	}
	if n := strings.Count(body, "[DONE]"); n != 1 {
		t.Fatalf("stream closed %d times, want 1: %s", n, body)
	}
}

// TestLoopBreaker_StreamMessagesIntercepted is the same rule for the Anthropic
// entry: the prompt arrives as a text delta and the message closes once.
func TestLoopBreaker_StreamMessagesIntercepted(t *testing.T) {
	core.ResetBreaker()
	defer core.ResetBreaker()

	primeSession(t, "stream-messages-session", 3)

	req := &core.ChatRequest{
		Model:      "auto",
		Stream:     true,
		SessionKey: "stream-messages-session",
		Messages:   loopMessagesRound(3),
	}
	w := httptest.NewRecorder()
	StreamMessages(w, req, "auto")

	body := w.Body.String()
	if !strings.Contains(body, "XYLEM_LOOP_BREAKER") {
		t.Fatalf("stream was not intercepted: %s", body)
	}
	if !strings.Contains(body, "event: content_block_delta") {
		t.Fatalf("breaker prompt did not arrive as a text delta: %s", body)
	}
	if n := strings.Count(body, "event: message_stop"); n != 1 {
		t.Fatalf("message_stop appears %d times, want 1: %s", n, body)
	}
}

// TestLoopBreaker_StatsField drives the real HTTP handler and checks the
// interception lands in the request ledger. The core package has the unit test
// for RecordRequest; this one proves the HTTP path sets the field.
func TestLoopBreaker_StatsField(t *testing.T) {
	core.ResetBreaker()
	defer core.ResetBreaker()

	for i := 0; i < 4; i++ {
		body := loopBodyRound(i)
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Session-Id", "stats-integration-session")
		req.RemoteAddr = "127.0.0.1:12345"

		w := httptest.NewRecorder()
		ChatCompletions(w, req)
		if i == 3 && w.Code != 200 {
			t.Fatalf("4th request: status = %d, want 200 (body: %s)", w.Code, w.Body.String())
		}
	}

	found := false
	for _, r := range core.GetStats().Recent {
		if r.Breaker == "loop" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected stats to contain a request with breaker='loop'")
	}
}
