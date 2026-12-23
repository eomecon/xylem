package protocol

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eomecon/xylem/internal/core"
)

// The OpenAI usage chunk: last frame before [DONE], empty choices list, and
// only when the client asked for it. The counts themselves come from the
// upstream's own final frame, which carries no content — Write has to keep
// them even though it writes nothing for that frame.

// chatUsageFrames returns the data frames of a stream that carry usage.
func chatUsageFrames(t *testing.T, body string) []map[string]any {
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

func TestChatStreamUsageChunkRespectsIncludeUsage(t *testing.T) {
	usage := &core.Usage{PromptTokens: 3236, CompletionTokens: 8, TotalTokens: 3244, CachedTokens: 3200}

	for _, on := range []bool{true, false} {
		rec := httptest.NewRecorder()
		stream, ok := NewChatStream(rec, "xylem-auto-1.1")
		if !ok {
			t.Fatal("NewChatStream refused a ResponseRecorder")
		}
		stream.SetIncludeUsage(on)
		if err := stream.Write(core.Chunk{ID: "chatcmpl-1", Model: "gpt-4o", Content: "hi"}); err != nil {
			t.Fatalf("Write: %v", err)
		}
		stream.Finish("stop", usage)
		body := rec.Body.String()

		frames := chatUsageFrames(t, body)
		if !on {
			if len(frames) != 0 {
				t.Fatalf("usage chunk sent without include_usage: %#v", frames[0])
			}
			continue
		}
		if len(frames) != 1 {
			t.Fatalf("want one usage chunk, got %d\n%s", len(frames), body)
		}
		frame := frames[0]
		choices, ok := frame["choices"].([]any)
		if !ok || len(choices) != 0 {
			t.Fatalf("usage chunk choices = %#v, want an empty array", frame["choices"])
		}
		got, _ := frame["usage"].(map[string]any)
		if got["prompt_tokens"] != float64(3236) || got["completion_tokens"] != float64(8) || got["total_tokens"] != float64(3244) {
			t.Fatalf("counts not carried: %#v", got)
		}
		details, _ := got["prompt_tokens_details"].(map[string]any)
		if details["cached_tokens"] != float64(3200) {
			t.Fatalf("prompt_tokens_details.cached_tokens = %#v, want 3200", details["cached_tokens"])
		}
		if frame["model"] != "xylem-auto-1.1" || frame["object"] != "chat.completion.chunk" || frame["id"] != "chatcmpl-1" {
			t.Fatalf("usage chunk is not framed like a chat chunk: %#v", frame)
		}
		// It closes the stream: only [DONE] follows.
		if strings.Index(body, `"usage"`) > strings.Index(body, "[DONE]") {
			t.Fatalf("usage chunk after [DONE]\n%s", body)
		}
	}
}

// TestChatStreamUsesTheCountsTheUpstreamSent proves Write keeps the usage of a
// content-less final frame: it is the only place OpenAI reports the numbers.
func TestChatStreamUsesTheCountsTheUpstreamSent(t *testing.T) {
	rec := httptest.NewRecorder()
	stream, ok := NewChatStream(rec, "xylem-auto-1.1")
	if !ok {
		t.Fatal("NewChatStream refused a ResponseRecorder")
	}
	stream.SetIncludeUsage(true)
	// The upstream's last frame: a finish reason and the counts, no content.
	if err := stream.Write(core.Chunk{
		ID: "chatcmpl-1", Model: "gpt-4o", FinishReason: "stop",
		Usage: &core.Usage{PromptTokens: 3236, CompletionTokens: 8, TotalTokens: 3244, CachedTokens: 3200},
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	// The handler passes the ledger's view of the usage; nil means "use what
	// the chunks carried".
	stream.Finish("stop", nil)

	frames := chatUsageFrames(t, rec.Body.String())
	if len(frames) != 1 {
		t.Fatalf("want one usage chunk, got %d\n%s", len(frames), rec.Body.String())
	}
	usage, _ := frames[0]["usage"].(map[string]any)
	details, _ := usage["prompt_tokens_details"].(map[string]any)
	if details["cached_tokens"] != float64(3200) || usage["prompt_tokens"] != float64(3236) {
		t.Fatalf("chunk usage not carried: %#v", usage)
	}
}

// TestChatStreamFinishUsageWinsOverChunks pins the precedence: the caller's
// usage is the whole answer's count, so a later Finish must not fall back to
// the chunk it saw first.
func TestChatStreamFinishUsageWinsOverChunks(t *testing.T) {
	rec := httptest.NewRecorder()
	stream, ok := NewChatStream(rec, "xylem-auto-1.1")
	if !ok {
		t.Fatal("NewChatStream refused a ResponseRecorder")
	}
	stream.SetIncludeUsage(true)
	_ = stream.Write(core.Chunk{ID: "chatcmpl-1", Content: "hi", Usage: &core.Usage{PromptTokens: 3, CompletionTokens: 1}})
	stream.Finish("stop", &core.Usage{PromptTokens: 3236, CompletionTokens: 8, TotalTokens: 3244, CachedTokens: 3200})
	stream.Finish("stop", &core.Usage{PromptTokens: 3236, CompletionTokens: 8, TotalTokens: 3244, CachedTokens: 3200})

	frames := chatUsageFrames(t, rec.Body.String())
	if len(frames) != 1 {
		t.Fatalf("want one usage chunk after a repeated Finish, got %d\n%s", len(frames), rec.Body.String())
	}
	usage, _ := frames[0]["usage"].(map[string]any)
	if usage["prompt_tokens"] != float64(3236) {
		t.Fatalf("prompt_tokens = %#v, want the caller's 3236", usage["prompt_tokens"])
	}
}

// TestChatStreamSendsNoUsageChunkWithoutCounts pins the fallback: a stream that
// saw no usage at all must not invent a zeroed one, which a client would read
// as "this answer was free".
func TestChatStreamSendsNoUsageChunkWithoutCounts(t *testing.T) {
	rec := httptest.NewRecorder()
	stream, ok := NewChatStream(rec, "xylem-auto-1.1")
	if !ok {
		t.Fatal("NewChatStream refused a ResponseRecorder")
	}
	stream.SetIncludeUsage(true)
	_ = stream.Write(core.Chunk{ID: "chatcmpl-1", Content: "hi"})
	stream.Finish("stop", nil)

	if frames := chatUsageFrames(t, rec.Body.String()); len(frames) != 0 {
		t.Fatalf("usage chunk invented without counts: %#v", frames[0])
	}
}

// TestResponsesStreamCompletedCarriesCachedTokens keeps the Responses entry on
// the OpenAI cache shape: the one-shot response reports
// usage.input_tokens_details.cached_tokens, so the streamed response.completed
// has to report the same field instead of dropping it.
func TestResponsesStreamCompletedCarriesCachedTokens(t *testing.T) {
	rec := httptest.NewRecorder()
	stream, ok := NewResponsesStream(rec, "xylem-auto-1.1")
	if !ok {
		t.Fatal("ResponseRecorder should expose http.Flusher")
	}
	if err := stream.Write(core.Chunk{ID: "resp_1", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	stream.Finish("stop", &core.Usage{PromptTokens: 3236, CompletionTokens: 8, TotalTokens: 3244, CachedTokens: 3200})

	var completed map[string]any
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			continue
		}
		if ev["type"] == "response.completed" {
			completed = ev
		}
	}
	if completed == nil {
		t.Fatalf("no response.completed event\n%s", rec.Body.String())
	}
	resp, _ := completed["response"].(map[string]any)
	usage, _ := resp["usage"].(map[string]any)
	details, _ := usage["input_tokens_details"].(map[string]any)
	if details["cached_tokens"] != float64(3200) {
		t.Fatalf("input_tokens_details.cached_tokens = %#v, want 3200", details["cached_tokens"])
	}
	if usage["input_tokens"] != float64(3236) || usage["output_tokens"] != float64(8) {
		t.Fatalf("counts changed: %#v", usage)
	}
	// The Anthropic dialect's cache fields must not leak into Responses.
	if _, ok := usage["cache_read_input_tokens"]; ok {
		t.Fatalf("Responses usage picked up an Anthropic cache field: %#v", usage)
	}
	// Nor may the OpenAI chat shape leak in.
	if _, ok := usage["prompt_tokens_details"]; ok {
		t.Fatalf("Responses usage carries prompt_tokens_details: %#v", usage)
	}
}
