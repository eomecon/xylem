package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The usage chunk on the streaming OpenAI entry.
//
// OpenAI sends the token counts in a final chunk whose choices list is empty,
// and only when the client asked for it with stream_options.include_usage.
// Downstream tools read the cache hit from prompt_tokens_details.cached_tokens,
// so that nested object is the part that matters here.

// usageFrames returns every data frame of a stream that carries a usage
// object, in order.
func usageFrames(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &frame); err != nil {
			continue
		}
		if _, ok := frame["usage"]; ok {
			out = append(out, frame)
		}
	}
	return out
}

// includeUsageAsked reports whether the gateway asked its upstream for usage.
func includeUsageAsked(body map[string]any) bool {
	opts, ok := body["stream_options"].(map[string]any)
	if !ok {
		return false
	}
	return opts["include_usage"] == true
}

// cachedUsage is the upstream's answer to a 3K-token prompt whose prefix was
// already cached.
func cachedUsage() map[string]any {
	return map[string]any{
		"prompt_tokens": 3236, "completion_tokens": 8, "total_tokens": 3244,
		"prompt_tokens_details": map[string]any{"cached_tokens": 3200},
	}
}

// TestChatCompletionsStreamUsageChunkOnRequest proves the range: a client that
// sends stream_options.include_usage gets the OpenAI usage chunk — empty
// choices, the counts, and the cache hit in prompt_tokens_details.cached_tokens.
func TestChatCompletionsStreamUsageChunkOnRequest(t *testing.T) {
	up := newStreamingUpstream(t)
	up.chunks = []string{"he", "llo"}
	up.usage = cachedUsage()
	initStreamRegistry(t, up.srv.URL, "")

	srv := httptest.NewServer(http.HandlerFunc(ChatCompletions))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(`{"model":"gpt-4o","stream":true,"stream_options":{"include_usage":true},`+
			`"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _, _ := readStream(t, resp)

	frames := usageFrames(t, body)
	if len(frames) != 1 {
		t.Fatalf("want exactly one usage frame, got %d\n%s", len(frames), body)
	}
	frame := frames[0]
	// The usage frame is not part of the answer: its choices list is empty.
	choices, ok := frame["choices"].([]any)
	if !ok || len(choices) != 0 {
		t.Fatalf("usage chunk choices = %#v, want an empty array", frame["choices"])
	}
	usage, _ := frame["usage"].(map[string]any)
	if usage["prompt_tokens"] != float64(3236) || usage["completion_tokens"] != float64(8) || usage["total_tokens"] != float64(3244) {
		t.Fatalf("usage counts not carried: %#v", usage)
	}
	details, _ := usage["prompt_tokens_details"].(map[string]any)
	if details["cached_tokens"] != float64(3200) {
		t.Fatalf("prompt_tokens_details.cached_tokens = %#v, want 3200\n%s", details["cached_tokens"], body)
	}
	// The flat field stays for the callers that already read it.
	if usage["cached_tokens"] != float64(3200) {
		t.Fatalf("flat cached_tokens = %#v, want 3200", usage["cached_tokens"])
	}
	// It closes the stream: only the finishing chunk and [DONE] follow it.
	usageAt := strings.LastIndex(body, `"usage":`)
	finishAt := strings.LastIndex(body, `"finish_reason":"stop"`)
	if usageAt < 0 || finishAt < 0 || usageAt < finishAt {
		t.Fatalf("usage frame is not the last frame before [DONE]\n%s", body)
	}
	// The upstream is asked for the counts either way: the ledger needs them.
	if !includeUsageAsked(up.lastBody) {
		t.Fatalf("upstream was not asked for usage: %#v", up.lastBody["stream_options"])
	}
}

// TestChatCompletionsStreamNoUsageChunkUnlessAsked proves the gate: without
// stream_options.include_usage the stream keeps its old shape (no usage frame),
// while the upstream is still asked for the counts.
func TestChatCompletionsStreamNoUsageChunkUnlessAsked(t *testing.T) {
	up := newStreamingUpstream(t)
	up.chunks = []string{"he", "llo"}
	up.usage = cachedUsage()
	initStreamRegistry(t, up.srv.URL, "")

	srv := httptest.NewServer(http.HandlerFunc(ChatCompletions))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(`{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _, _ := readStream(t, resp)

	if frames := usageFrames(t, body); len(frames) != 0 {
		t.Fatalf("usage chunk sent without include_usage: %#v", frames[0])
	}
	if !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("stream did not close\n%s", body)
	}
	if !includeUsageAsked(up.lastBody) {
		t.Fatalf("upstream was not asked for usage: %#v", up.lastBody["stream_options"])
	}
}

// TestChatCompletionsStreamUsageChunkWhenReplayed proves the one-shot fallback
// carries the counts too: the replayed stream has no usage-carrying upstream
// chunk, so the handler has to pass the response's usage to Finish itself.
func TestChatCompletionsStreamUsageChunkWhenReplayed(t *testing.T) {
	// The upstream answers with a plain JSON body (no SSE), so the gateway
	// fetches the answer in one shot and replays it frame by frame.
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","model":"gpt-4o","choices":[{"index":0,` +
			`"message":{"role":"assistant","content":"whole answer"},"finish_reason":"stop"}],` +
			`"usage":{"prompt_tokens":3236,"completion_tokens":8,"total_tokens":3244,` +
			`"prompt_tokens_details":{"cached_tokens":3200}}}`))
	}))
	defer up.Close()
	initStreamRegistry(t, up.URL, "")

	srv := httptest.NewServer(http.HandlerFunc(ChatCompletions))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(`{"model":"gpt-4o","stream":true,"stream_options":{"include_usage":true},`+
			`"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _, _ := readStream(t, resp)

	frames := usageFrames(t, body)
	if len(frames) != 1 {
		t.Fatalf("want exactly one usage frame, got %d\n%s", len(frames), body)
	}
	usage, _ := frames[0]["usage"].(map[string]any)
	details, _ := usage["prompt_tokens_details"].(map[string]any)
	if details["cached_tokens"] != float64(3200) {
		t.Fatalf("replayed stream lost the cache hit: %#v\n%s", usage, body)
	}
}
