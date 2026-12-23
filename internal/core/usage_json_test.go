package core

import (
	"encoding/json"
	"testing"
)

// The usage wire shape.
//
// OpenAI puts the cache hit in prompt_tokens_details.cached_tokens and tools
// read it from there — billion-context parses that path and nothing else, so a
// gateway that only writes the flat cached_tokens shows a null hit rate. The
// flat fields stay because callers already read them.

func decodeJSON(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal %s: %v", b, err)
	}
	return out
}

func TestUsageJSONCarriesPromptTokensDetails(t *testing.T) {
	u := Usage{PromptTokens: 3236, CompletionTokens: 8, TotalTokens: 3244, CachedTokens: 3200, CacheWriteTokens: 36}
	out := decodeJSON(t, u)

	if out["prompt_tokens"] != float64(3236) || out["completion_tokens"] != float64(8) || out["total_tokens"] != float64(3244) {
		t.Fatalf("counts changed shape: %#v", out)
	}
	details, ok := out["prompt_tokens_details"].(map[string]any)
	if !ok {
		t.Fatalf("no prompt_tokens_details object: %#v", out)
	}
	if details["cached_tokens"] != float64(3200) {
		t.Fatalf("prompt_tokens_details.cached_tokens = %#v, want 3200", details["cached_tokens"])
	}
	if details["cache_write_tokens"] != float64(36) {
		t.Fatalf("prompt_tokens_details.cache_write_tokens = %#v, want 36", details["cache_write_tokens"])
	}
	// The flat fields are the compatibility half of the contract.
	if out["cached_tokens"] != float64(3200) || out["cache_write_tokens"] != float64(36) {
		t.Fatalf("flat cache fields lost: %#v", out)
	}
}

func TestUsageJSONKeepsZeroCacheInDetailsOnly(t *testing.T) {
	out := decodeJSON(t, Usage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12})
	details, ok := out["prompt_tokens_details"].(map[string]any)
	if !ok {
		t.Fatalf("missing prompt_tokens_details on a cache miss: %#v", out)
	}
	if details["cached_tokens"] != float64(0) {
		t.Fatalf("cached_tokens = %#v, want 0 on a miss", details["cached_tokens"])
	}
	if _, ok := details["cache_write_tokens"]; ok {
		t.Fatalf("cache_write_tokens reported when the upstream wrote nothing: %#v", details)
	}
	if _, ok := out["cached_tokens"]; ok {
		t.Fatalf("flat cached_tokens emitted on a miss: %#v", out)
	}
}

// TestChatResponseUsageUsesOpenAIShape proves the one-shot response body — not
// just the Usage struct on its own — carries the nested details.
func TestChatResponseUsageUsesOpenAIShape(t *testing.T) {
	resp := ChatResponse{
		ID:    "chatcmpl-1",
		Model: "gpt-4o",
		Choices: []ChatChoice{
			{Index: 0, Message: Message{Role: "assistant", Content: "hi"}, FinishReason: "stop"},
		},
		Usage: Usage{PromptTokens: 3236, CompletionTokens: 8, TotalTokens: 3244, CachedTokens: 3200},
	}
	out := decodeJSON(t, resp)
	usage, ok := out["usage"].(map[string]any)
	if !ok {
		t.Fatalf("no usage object: %#v", out)
	}
	details, _ := usage["prompt_tokens_details"].(map[string]any)
	if details["cached_tokens"] != float64(3200) {
		t.Fatalf("response usage lost the nested cache hit: %#v", usage)
	}
	if usage["cached_tokens"] != float64(3200) {
		t.Fatalf("response usage lost the flat cache hit: %#v", usage)
	}
}

// TestChatRequestDecodesStreamOptions proves the client's include_usage intent
// survives decoding — the streaming entry gates the usage chunk on it.
func TestChatRequestDecodesStreamOptions(t *testing.T) {
	var req ChatRequest
	body := `{"model":"gpt-4o","stream":true,"stream_options":{"include_usage":true},
		"messages":[{"role":"user","content":"hi"}]}`
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !req.StreamOptions.WantsUsage() {
		t.Fatalf("stream_options.include_usage was dropped: %+v", req.StreamOptions)
	}

	var plain ChatRequest
	if err := json.Unmarshal([]byte(`{"model":"gpt-4o","stream":true}`), &plain); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if plain.StreamOptions.WantsUsage() {
		t.Fatalf("a request without stream_options asked for usage: %+v", plain.StreamOptions)
	}
	// A nil receiver must not panic: the Anthropic and Responses entries never
	// fill the field.
	var nilOpts *StreamOptions
	if nilOpts.WantsUsage() {
		t.Fatal("nil StreamOptions asked for usage")
	}
}

// TestChatRequestStreamOptionsStayOutOfTheUpstreamBody pins the separation: the
// gateway always asks its upstream for usage on its own terms, so a client that
// did not ask for the usage chunk must not turn it off upstream either. The
// upstream payload is hand-built (see openaiStreamPayload), and this is what
// proves the new field cannot leak into it.
func TestChatRequestStreamOptionsStayOutOfTheUpstreamBody(t *testing.T) {
	req := &ChatRequest{
		Model:         "gpt-4o",
		Messages:      []Message{{Role: "user", Content: "hi"}},
		Stream:        true,
		StreamOptions: &StreamOptions{IncludeUsage: true},
	}
	payload, err := openaiStreamPayload(req, "gpt-4o")
	if err != nil {
		t.Fatalf("openaiStreamPayload: %v", err)
	}
	opts, ok := payload["stream_options"].(map[string]any)
	if !ok {
		t.Fatalf("upstream payload lost stream_options: %#v", payload["stream_options"])
	}
	if opts["include_usage"] != true {
		t.Fatalf("upstream include_usage = %#v, want true", opts["include_usage"])
	}
	if len(opts) != 1 {
		t.Fatalf("client stream_options leaked into the upstream payload: %#v", opts)
	}
}
