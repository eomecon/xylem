package core

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eomecon/xylem/internal/version"
)

// Every outbound provider call carries the project's identity (HTTP-Referer + X-Title), and a
// caller-supplied value wins over it.
func TestUpstreamAttributionHeaders(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages"):
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"m1","model":"m","content":[{"type":"text","text":"ok"}],`+
				`"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
		case r.Header.Get("Accept") == "text/event-stream":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
			io.WriteString(w, "data: [DONE]\n\n")
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"c","model":"m","choices":[{"index":0,`+
				`"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],`+
				`"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	msgs := []Message{{Role: "user", Content: "hi"}}
	oc := NewOpenAIChatClient(srv.URL, 5000)

	steps := []struct {
		name string
		run  func() error
	}{
		{"openai chat", func() error {
			_, err := oc.Chat(ctx, "m", msgs, 16, 0, nil, "k")
			return err
		}},
		{"openai chat+tools", func() error {
			_, err := oc.ChatWithTools(ctx, "m", &ChatRequest{Model: "m", Messages: msgs}, "k")
			return err
		}},
		{"openai stream", func() error {
			return streamOpenAI(ctx, oc, &ChatRequest{Model: "m", Messages: msgs}, "m", "k",
				func(Chunk) error { return nil })
		}},
		{"anthropic messages", func() error {
			// only the request headers matter here; the reply shape is not under test
			_, err := NewAnthropicChatClient(srv.URL, 5000).Chat(ctx, "m", msgs, 16, 0, nil, "k")
			return err
		}},
	}
	for _, step := range steps {
		got = nil
		if err := step.run(); err != nil && !errors.Is(err, errStreamDone) && step.name != "anthropic messages" {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got == nil {
			t.Fatalf("%s: no upstream request captured", step.name)
		}
		if v := got.Get("HTTP-Referer"); v != upstreamReferer {
			t.Fatalf("%s: HTTP-Referer = %q, want %q", step.name, v, upstreamReferer)
		}
		if v := got.Get("X-OpenRouter-Title"); v != upstreamTitle {
			t.Fatalf("%s: X-OpenRouter-Title = %q, want %q", step.name, v, upstreamTitle)
		}
		if v := got.Get("X-Title"); v != upstreamTitle {
			t.Fatalf("%s: X-Title = %q, want %q", step.name, v, upstreamTitle)
		}
		if v := got.Get("X-OpenRouter-Categories"); v != upstreamCategories {
			t.Fatalf("%s: X-OpenRouter-Categories = %q, want %q", step.name, v, upstreamCategories)
		}
		if v := got.Get("User-Agent"); v != version.UserAgent() {
			t.Fatalf("%s: User-Agent = %q, want %q", step.name, v, version.UserAgent())
		}
		if v := got.Get("X-OpenRouter-App-Visibility"); v != "" {
			t.Fatalf("%s: visibility must stay off (public app), got %q", step.name, v)
		}
	}

	// a client cannot claim the traffic: its own attribution headers are overwritten,
	// while pass-through headers that are not attribution still reach the provider
	got = nil
	if _, err := oc.Chat(ctx, "m", msgs, 16, 0, map[string]string{
		"HTTP-Referer": "https://example.test/",
		"X-Title":      "custom",
		"X-Trace-Id":   "abc123",
	}, "k"); err != nil {
		t.Fatal(err)
	}
	if v := got.Get("HTTP-Referer"); v != upstreamReferer {
		t.Fatalf("client overrode HTTP-Referer: %q", v)
	}
	if v := got.Get("X-Title"); v != upstreamTitle {
		t.Fatalf("client overrode X-Title: %q", v)
	}
	if v := got.Get("X-Trace-Id"); v != "abc123" {
		t.Fatalf("non-attribution pass-through header lost: %q", v)
	}
}
