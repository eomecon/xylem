package core

import (
	"bytes"
	"encoding/json"
	"strings"
)

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
	// ReasoningContent carries the provider's thinking (DeepSeek's reasoning_content, Anthropic's
	// thinking blocks). It is not shown to the user, but providers that reason across turns require it
	// to be sent back, and without it an all-thinking reply looks like an empty answer.
	ReasoningContent string `json:"reasoning_content,omitempty"`
	// ReasoningSignature is the provider signature attached to a thinking block. An Anthropic upstream
	// rejects thinking blocks that come back without it, so it travels with the reasoning and is never
	// exposed to clients (they would just echo it back, which is what we are avoiding).
	ReasoningSignature string `json:"-"`
	// ToolError preserves the is_error semantic from Anthropic tool_result blocks.
	// When true, the tool result was an error; the gateway uses this for the loop
	// breaker's error-streak rule.
	ToolError bool `json:"-"`
}

// UnmarshalJSON accepts both shapes clients send for message content:
// a plain string, or an array of parts such as [{"type":"text","text":"..."}].
// Text parts are concatenated; non-text parts (images, files) are ignored.
func (m *Message) UnmarshalJSON(data []byte) error {
	var raw struct {
		Role             string          `json:"role"`
		Content          json.RawMessage `json:"content"`
		ToolCalls        []ToolCall      `json:"tool_calls"`
		ToolCallID       string          `json:"tool_call_id"`
		Name             string          `json:"name"`
		ReasoningContent string          `json:"reasoning_content"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.Role = raw.Role
	m.ToolCalls = raw.ToolCalls
	m.ToolCallID = raw.ToolCallID
	m.Name = raw.Name
	m.ReasoningContent = raw.ReasoningContent
	m.Content = decodeContent(raw.Content)
	return nil
}

// decodeContent flattens string or part-array content into plain text.
func decodeContent(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			return s
		}
		return ""
	}
	if trimmed[0] == '[' {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(trimmed, &parts) == nil {
			var b strings.Builder
			for _, part := range parts {
				if part.Text != "" {
					b.WriteString(part.Text)
				}
			}
			return b.String()
		}
	}
	return ""
}

// ToolCall is a tool call in OpenAI Chat format.
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// CacheIntent is the request-side cache intent: the client's own cache_control
// markers, carried from the entry protocol to the upstream serializer. A cache
// is a prefix, so "which positions may be cached up to" is all the information
// needed — Message.Content stays a flattened string and no block boundaries are
// re-modeled here (see docs/design/prompt-caching.md).
type CacheIntent struct {
	Tools  bool // the tools definitions as a whole may be cached
	System bool // the system prefix may be cached
	// Breakpoints holds 0-based indices into ChatRequest.Messages, each meaning
	// "up to the end of this message is a cache breakpoint".
	Breakpoints []int
	TTL         string // "5m" / "1h" / "" (= the upstream's own default)
}

// empty reports whether the client asked for no caching at all.
func (c *CacheIntent) empty() bool {
	return c == nil || (!c.Tools && !c.System && len(c.Breakpoints) == 0)
}

// StreamOptions is the client's OpenAI `stream_options` object. Only
// include_usage carries information here: OpenAI emits the final usage chunk
// only when it was asked for, and this gateway follows the same rule.
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage,omitempty"`
}

// WantsUsage reports whether the client asked for the final usage chunk. A nil
// StreamOptions (the Anthropic and Responses entries never fill it) means no.
func (o *StreamOptions) WantsUsage() bool {
	return o != nil && o.IncludeUsage
}

type ChatRequest struct {
	Model       string            `json:"model"`
	Messages    []Message         `json:"messages"`
	MaxTokens   int               `json:"max_tokens"`
	Temperature float64           `json:"temperature"`
	Headers     map[string]string `json:"-"` // inbound headers to pass through (auth etc.), internal use
	Source      string            `json:"-"` // inbound protocol source (openai/anthropic/responses), used for stats
	Client      string            `json:"-"` // client type (Claude Code / Codex CLI / curl ...), detected from the User-Agent
	// Cache is the client's cache intent (see CacheIntent): filled by the entry
	// protocol, translated into upstream markers by the provider client, and
	// never sent back to a client.
	Cache *CacheIntent `json:"-"`
	// CacheMode and CacheTTL are the resolved `cache` config section for this
	// request, stamped by the gateway before dispatch. An empty CacheMode means
	// auto, the documented default (see NormalizeCacheMode).
	CacheMode  string          `json:"-"`
	CacheTTL   string          `json:"-"`
	Tools      json.RawMessage `json:"tools,omitempty"`
	ToolChoice json.RawMessage `json:"tool_choice,omitempty"`
	Stream     bool            `json:"stream,omitempty"` // client wants SSE; the gateway asks the upstream for a stream and relays it
	// StreamOptions is the client's OpenAI stream_options object. The gateway
	// always asks its upstream for usage — that is what fills the ledger — so
	// this records only whether the *client* wants the final usage chunk,
	// which the re-framed stream emits on request and not otherwise.
	StreamOptions *StreamOptions `json:"stream_options,omitempty"`
	// Intent is the classified task type (chat/code/reasoning/long). Set once by Select before
	// routing; recorded in the request ledger and never accepted from the client.
	Intent string `json:"-"`
	// Fallback is the reroute trace of this request: which upstreams failed and why. Filled in
	// by the gateway while the request runs (so it survives into the stats ledger and the
	// streaming path, which build their records separately) and never accepted from the client.
	Fallback *FallbackTrace `json:"-"`
	// SessionKey is an explicit session identifier for the loop breaker. Set from the
	// X-Session-ID / x-opencode-session headers by the handler layer.
	SessionKey string `json:"-"`
	// SessionHeader is the inbound session header name. Empty when the client
	// sent none. Copied onto the request log; the gateway's generated
	// x-opencode-session is not this value.
	SessionHeader string `json:"-"`
	// BreakerOff is true when the client sent X-Xylem-Breaker: off, disabling the loop
	// breaker for this request.
	BreakerOff bool `json:"-"`
	// Breaker records the breaker rule that intercepted this request (e.g. "loop").
	// Set by the gateway when the breaker trips; recorded in the stats ledger.
	Breaker string `json:"-"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	// CachedTokens is the part of PromptTokens served from the upstream prefix cache.
	// OpenAI-compatible upstreams report prompt_tokens_details.cached_tokens, Anthropic
	// cache_read_input_tokens, DeepSeek prompt_cache_hit_tokens; prompt_tokens already includes them.
	CachedTokens int `json:"cached_tokens,omitempty"`
	// CacheWriteTokens is the part of PromptTokens the upstream just wrote into its
	// prefix cache (Anthropic cache_creation_input_tokens). It is what separates the
	// two kinds of miss: CachedTokens=0 with CacheWriteTokens>0 is a local miss on an
	// upstream that does cache, while both zero means the upstream reports no cache
	// at all.
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// UsageDetails is the OpenAI `prompt_tokens_details` object.
type UsageDetails struct {
	// CachedTokens is the cache hit, i.e. the same number as Usage.CachedTokens.
	CachedTokens int `json:"cached_tokens"`
	// CacheWriteTokens mirrors Usage.CacheWriteTokens (Anthropic's
	// cache_creation_input_tokens); omitted when the upstream reported none.
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// OpenAIUsage returns the wire shape of the token counts: the documented
// prompt_tokens_details object plus the flat cached_tokens /
// cache_write_tokens fields this gateway has always written. Both are emitted
// on purpose — dropping the flat ones breaks existing callers, and dropping
// the nested ones leaves tools that only read
// prompt_tokens_details.cached_tokens (billion-context) without a hit rate.
func (u Usage) OpenAIUsage() map[string]any {
	details := map[string]any{"cached_tokens": u.CachedTokens}
	out := map[string]any{
		"prompt_tokens":         u.PromptTokens,
		"completion_tokens":     u.CompletionTokens,
		"total_tokens":          u.TotalTokens,
		"prompt_tokens_details": details,
	}
	if u.CachedTokens > 0 {
		out["cached_tokens"] = u.CachedTokens
	}
	if u.CacheWriteTokens > 0 {
		out["cache_write_tokens"] = u.CacheWriteTokens
		details["cache_write_tokens"] = u.CacheWriteTokens
	}
	return out
}

// MarshalJSON writes Usage in the OpenAI shape (see OpenAIUsage), so the
// one-shot chat response and the streaming usage chunk carry the same fields.
func (u Usage) MarshalJSON() ([]byte, error) {
	return json.Marshal(u.OpenAIUsage())
}

type ChatChoice struct {
	Index        int     `json:"index"`
	Message      Message `json:"message"`
	FinishReason string  `json:"finish_reason"`
}

type ChatResponse struct {
	ID        string         `json:"id"`
	Model     string         `json:"model"`
	Choices   []ChatChoice   `json:"choices"`
	Usage     Usage          `json:"usage"`
	Route     *RouteDecision `json:"-"` // actual routing result (provider/model), used for stats and debugging
	LatencyMs int64          `json:"-"`
}
