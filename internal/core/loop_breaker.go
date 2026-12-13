package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Loop breaker: detects when a coding agent is stuck in a loop of identical
// tool calls and intercepts with a synthetic response that tells the model
// to change approach.
//
// The breaker is stateless per request: it keeps an in-memory map of session
// states, keyed by session identity (header or feature hash). Each request
// computes a "round signature" from its tool calls; if the same signature
// appears `threshold` times in a row, the request is intercepted.

// breakerPrompt is the synthetic assistant message injected when the breaker
// trips. It is bilingual (model reads English more reliably; users may read
// either). The last line is essential: without it the model thinks it said
// this itself and may continue from it.
const breakerPrompt = `[XYLEM_LOOP_BREAKER] Repeated identical tool call detected (4 rounds in a row) / 检测到连续 4 轮相同的工具调用。

Stop repeating this action. Do this instead:
1. Say what you are trying to achieve and what is blocking you.
2. Choose a different approach, or ask the user to intervene.
3. Do not retry the same tool call with the same arguments.

This message was produced by the gateway, not by the model.`

// sessionState tracks one session's loop-breaker state.
type sessionState struct {
	mu               sync.Mutex
	lastHash         string    // previous round's tool-call signature
	sameCount        int       // consecutive rounds with the same signature
	tripped          bool      // currently in breaker state
	trippedAt        time.Time // when the breaker tripped
	trippedHash      string    // the round hash that caused the trip
	lastSeen         time.Time // for idle cleanup
	lastMessagesHash string    // hash of the entire messages array (retry detection)
}

// breakerConfig holds the loop breaker configuration.
type breakerConfig struct {
	Enabled   bool          `json:"enabled"`
	Threshold int           `json:"threshold"`
	Cooldown  time.Duration `json:"cooldown"`
	Idle      time.Duration `json:"idle"`
}

// defaultBreakerConfig returns the default configuration.
func defaultBreakerConfig() breakerConfig {
	return breakerConfig{
		Enabled:   true,
		Threshold: 4,
		Cooldown:  90 * time.Second,
		Idle:      10 * time.Minute,
	}
}

// BreakerEnabledEnv is the deployment switch for the loop breaker. Unset keeps
// the built-in default (on); 0/false/off/no turns the breaker off for every
// client without a code change or a client-side header.
const BreakerEnabledEnv = "XYLEM_BREAKER_ENABLED"

// breakerDisabledByEnv reports whether the deployment switched the breaker off.
// It is read per judgment rather than cached so an env change takes effect on
// the next request (and so tests can flip it with t.Setenv).
func breakerDisabledByEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(BreakerEnabledEnv))) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

// breaker is the package-level loop breaker instance.
var breaker = newLoopBreaker()

// loopBreaker holds the session state map and configuration.
type loopBreaker struct {
	mu       sync.Mutex
	sessions map[string]*sessionState
	cfg      breakerConfig
	stopCh   chan struct{}
	stopOnce sync.Once
}

func newLoopBreaker() *loopBreaker {
	lb := &loopBreaker{
		sessions: make(map[string]*sessionState),
		cfg:      defaultBreakerConfig(),
		stopCh:   make(chan struct{}),
	}
	go lb.cleanupLoop()
	return lb
}

// cleanupLoop periodically removes idle sessions until Close is called.
func (lb *loopBreaker) cleanupLoop() {
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			lb.cleanup()
		case <-lb.stopCh:
			return
		}
	}
}

// Close stops the background cleanup goroutine. It is idempotent.
func (lb *loopBreaker) Close() {
	lb.stopOnce.Do(func() { close(lb.stopCh) })
}

// config returns a snapshot of the breaker configuration.
func (lb *loopBreaker) config() breakerConfig {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	return lb.cfg
}

// cleanup removes sessions that have been idle longer than the configured
// threshold.
//
// The map lock is never held while a session lock is taken: Judge holds a
// session lock for the whole judgment, so waiting on one under lb.mu would
// stall every other session. The map is snapshotted under lb.mu, the staleness
// check runs on the snapshot without any map lock, and the delete re-checks
// that the entry is still the one that was judged idle.
func (lb *loopBreaker) cleanup() {
	idle := lb.config().Idle
	if idle <= 0 {
		idle = 10 * time.Minute
	}
	cutoff := time.Now().Add(-idle)

	lb.mu.Lock()
	snapshot := make(map[string]*sessionState, len(lb.sessions))
	for k, s := range lb.sessions {
		snapshot[k] = s
	}
	lb.mu.Unlock()

	for k, s := range snapshot {
		s.mu.Lock()
		stale := s.lastSeen.Before(cutoff)
		s.mu.Unlock()
		if stale {
			lb.removeIfSame(k, s)
		}
	}
}

// removeIfSame deletes a session only when the map still maps the key to s.
// Judge may have raced with cleanup and replaced the entry; deleting blindly
// would orphan the state it is updating and lose its counter.
func (lb *loopBreaker) removeIfSame(key string, s *sessionState) {
	lb.mu.Lock()
	if lb.sessions[key] == s {
		delete(lb.sessions, key)
	}
	lb.mu.Unlock()
}

// JudgeResult is the outcome of a breaker judgment.
type JudgeResult struct {
	// Tripped is true if the breaker intercepted this request.
	Tripped bool
	// Reason is the breaker rule that fired (e.g. "loop").
	Reason string
}

// Judge evaluates whether a request should be intercepted by the loop breaker.
// It extracts the session key, computes the round signature, and updates state.
// If the breaker is tripped, it returns a synthetic ChatResponse.
func (lb *loopBreaker) Judge(req *ChatRequest) (JudgeResult, *ChatResponse) {
	if req == nil || req.BreakerOff {
		return JudgeResult{}, nil
	}
	cfg := lb.config()
	// The deployment switch (XYLEM_BREAKER_ENABLED=false) and the per-request
	// header (X-Xylem-Breaker: off) can only turn the breaker off, never on.
	if !cfg.Enabled || breakerDisabledByEnv() {
		return JudgeResult{}, nil
	}

	// Extract tool calls from the last assistant message.
	calls := extractToolCalls(req.Messages)
	if len(calls) == 0 {
		// No tool calls: this is a plain conversation turn. Reset the session
		// counter so that repeated identical questions are not intercepted.
		key := sessionKey(req)
		if key != "" {
			lb.resetSession(key)
		}
		return JudgeResult{}, nil
	}

	key := sessionKey(req)
	if key == "" {
		// Cannot identify the session: do not judge (design doc: "宁可不熔断，不能误杀").
		return JudgeResult{}, nil
	}

	hash := roundHash(calls)
	msgsHash := messagesHash(req.Messages)

	// lockCurrent rather than getOrCreate: cleanup may drop the entry between
	// the lookup and the lock, and counting into a state that is no longer in
	// the map would lose the round (the next Judge would start a new entry).
	state := lb.lockCurrent(key) // returns locked
	defer state.mu.Unlock()
	state.lastSeen = time.Now()

	threshold := cfg.Threshold
	if threshold <= 0 {
		threshold = 4
	}
	cooldown := cfg.Cooldown
	if cooldown <= 0 {
		cooldown = 90 * time.Second
	}

	// Retry detection: if the entire messages array is byte-for-byte identical
	// to the previous request AND the round hash matches, this is a duplicate
	// submission (client retry), not a real loop. Don't advance the counter.
	if msgsHash == state.lastMessagesHash && hash == state.lastHash && state.lastMessagesHash != "" {
		// Same request resent. If already tripped and in cooldown with the same
		// hash, still intercept (the client is retrying a looped request).
		// Otherwise, pass through without advancing the counter.
		if state.tripped && time.Since(state.trippedAt) < cooldown && hash == state.trippedHash {
			return JudgeResult{Tripped: true, Reason: "loop"}, syntheticResponse()
		}
		return JudgeResult{}, nil
	}
	state.lastMessagesHash = msgsHash

	// Check if we are in cooldown (already tripped).
	if state.tripped {
		if time.Since(state.trippedAt) < cooldown {
			// Still in cooldown: only intercept if the round hash matches the
			// one that tripped the breaker. Different content should pass through
			// — one false positive must not block the entire conversation.
			if hash == state.trippedHash {
				return JudgeResult{Tripped: true, Reason: "loop"}, syntheticResponse()
			}
			// Different tool calls during cooldown: let through and reset.
			state.tripped = false
			state.lastHash = hash
			state.sameCount = 1
			return JudgeResult{}, nil
		}
		// Cooldown expired: allow one request through (reset tripped).
		state.tripped = false
	}

	if hash == state.lastHash {
		state.sameCount++
	} else {
		state.lastHash = hash
		state.sameCount = 1
	}

	if state.sameCount >= threshold {
		state.tripped = true
		state.trippedAt = time.Now()
		state.trippedHash = hash
		state.sameCount = 0 // reset so next round after cooldown starts fresh
		return JudgeResult{Tripped: true, Reason: "loop"}, syntheticResponse()
	}

	return JudgeResult{}, nil
}

// resetSession clears the counter for a session (called on non-tool turns).
func (lb *loopBreaker) resetSession(key string) {
	state := lb.lockCurrent(key) // returns locked
	defer state.mu.Unlock()
	state.lastHash = ""
	state.sameCount = 0
	state.tripped = false
	state.trippedHash = ""
	state.lastMessagesHash = ""
	state.lastSeen = time.Now()
}

// getOrCreate returns the session state for a key, creating it if needed.
func (lb *loopBreaker) getOrCreate(key string) *sessionState {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	s, ok := lb.sessions[key]
	if !ok {
		s = &sessionState{lastSeen: time.Now()}
		lb.sessions[key] = s
	}
	return s
}

// lockCurrent returns the session state currently stored for key, locked, and
// creates it when absent. The caller must unlock it.
//
// cleanup can drop the entry between getOrCreate and the lock; re-checking
// under lb.mu and retrying with a fresh entry keeps the update on the state the
// map actually holds. A state created here has lastSeen=now, so cleanup never
// removes it and the loop cannot spin.
func (lb *loopBreaker) lockCurrent(key string) *sessionState {
	for {
		s := lb.getOrCreate(key)
		s.mu.Lock()
		lb.mu.Lock()
		current := lb.sessions[key] == s
		lb.mu.Unlock()
		if current {
			return s
		}
		s.mu.Unlock()
	}
}

// sessionKey derives a session identity from the request using the three-level
// fallback described in the design doc:
// 1. Explicit session header (X-Session-ID / x-opencode-session / X-Conversation-Id)
// 2. Feature hash: client + tools hash + full first user message hash
// 3. Empty (cannot identify → do not judge)
func sessionKey(req *ChatRequest) string {
	// Level 1: explicit session headers.
	//
	// Two sources on purpose: Headers holds the pass-through whitelist
	// (ExtractAuthHeaders) and reaches the core when a caller fills only that,
	// while SessionKey is what the HTTP handlers set from the full header list
	// — X-Session-Id and X-Conversation-Id are not auth headers and exist only
	// there. Both spellings of X-Session-Id are listed because these are exact
	// map lookups, not case-insensitive http.Header lookups.
	for _, h := range []string{"X-Session-Id", "X-Opencode-Session", "X-Conversation-Id",
		"X-Session-ID", "X-Claude-Code-Session-Id", "X-Claude-Session-Id"} {
		if v := req.Headers[h]; v != "" {
			return "h:" + v
		}
	}
	if req.SessionKey != "" {
		return "s:" + req.SessionKey
	}

	// Level 2: feature hash.
	// Use the FULL first user message (not just a prefix) to distinguish
	// different conversations that happen to start with the same greeting.
	// Two sessions starting with "hi" but with different full first messages
	// will have different hashes.
	client := req.Client
	if client == "" {
		return "" // no client info → cannot build feature hash
	}
	toolsHash := ""
	if len(req.Tools) > 0 {
		sum := sha256.Sum256(req.Tools)
		toolsHash = fmt.Sprintf("%x", sum[:8])
	}
	firstUser := firstUserContent(req.Messages)
	if firstUser == "" {
		return "" // no user message → cannot build feature hash
	}
	userSum := sha256.Sum256([]byte(firstUser))
	userHash := fmt.Sprintf("%x", userSum[:8])
	return fmt.Sprintf("f:%s:%s:%s", client, toolsHash, userHash)
}

// firstUserContent returns the full content of the first user message.
func firstUserContent(msgs []Message) string {
	for _, m := range msgs {
		if m.Role == "user" && m.Content != "" {
			return m.Content
		}
	}
	return ""
}

// extractToolCalls returns the tool calls from the LAST assistant message only.
// If the last assistant message has no tool calls (a normal text response),
// it returns nil — it does NOT scan backwards for older tool calls.
// This prevents a normal conversation turn from being treated as a continuation
// of an earlier tool-calling loop.
func extractToolCalls(msgs []Message) []ToolCall {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			// Found the last assistant message. Return its tool calls (may be nil/empty).
			return msgs[i].ToolCalls
		}
	}
	return nil
}

// roundHash computes a normalized signature for a set of tool calls.
// The same batch of calls with different argument key ordering or different
// call ordering produces the same hash.
func roundHash(calls []ToolCall) string {
	parts := make([]string, 0, len(calls))
	for _, c := range calls {
		parts = append(parts, c.Function.Name+"|"+normalizeJSON(c.Function.Arguments))
	}
	sort.Strings(parts)
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:16]
}

// messagesHash computes a signature for the entire messages array.
// Used to detect retry/duplicate submissions: if the messages array is
// byte-for-byte identical to the previous request, it is a retry, not a loop.
func messagesHash(msgs []Message) string {
	h := sha256.New()
	for _, m := range msgs {
		h.Write([]byte(m.Role))
		h.Write([]byte{0})
		h.Write([]byte(m.Content))
		h.Write([]byte{0})
		if len(m.ToolCalls) > 0 {
			b, _ := json.Marshal(m.ToolCalls)
			h.Write(b)
		}
		h.Write([]byte{0})
		if m.ToolCallID != "" {
			h.Write([]byte(m.ToolCallID))
		}
		h.Write([]byte{1})
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:16]
}

// normalizeJSON sorts object keys recursively and re-serializes, so that
// {"b":1,"a":2} and {"a":2,"b":1} produce the same string.
func normalizeJSON(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		// Not valid JSON: return as-is (the raw string is still a stable signature).
		return s
	}
	b, err := json.Marshal(sortKeys(v))
	if err != nil {
		return s
	}
	return string(b)
}

// sortKeys recursively sorts map keys.
func sortKeys(v any) any {
	switch val := v.(type) {
	case map[string]any:
		sorted := make(map[string]any, len(val))
		for k, v2 := range val {
			sorted[k] = sortKeys(v2)
		}
		return sorted
	case []any:
		out := make([]any, len(val))
		for i, v2 := range val {
			out[i] = sortKeys(v2)
		}
		return out
	default:
		return v
	}
}

// syntheticResponse builds the HTTP 200 response the breaker returns.
func syntheticResponse() *ChatResponse {
	return &ChatResponse{
		ID:    "breaker-loop",
		Model: "xylem-breaker",
		Choices: []ChatChoice{{
			Index: 0,
			Message: Message{
				Role:    "assistant",
				Content: breakerPrompt,
			},
			FinishReason: "stop",
		}},
		Usage: Usage{},
	}
}

// BreakerTripped returns a synthetic ChatResponse for a tripped breaker.
// Exported for use by the streaming path.
func BreakerTripped() *ChatResponse {
	return syntheticResponse()
}

// JudgeBreaker is the package-level entry point for the breaker judgment.
func JudgeBreaker(req *ChatRequest) (JudgeResult, *ChatResponse) {
	return breaker.Judge(req)
}

// ResetBreaker clears all session state (for testing).
func ResetBreaker() {
	breaker.mu.Lock()
	breaker.sessions = make(map[string]*sessionState)
	breaker.mu.Unlock()
}

// SetBreakerConfig updates the breaker configuration (for testing or future config integration).
func SetBreakerConfig(cfg breakerConfig) {
	breaker.mu.Lock()
	breaker.cfg = cfg
	breaker.mu.Unlock()
}

// StopBreaker stops the package-level breaker's cleanup goroutine. The server
// ends with os.Exit-ish semantics (app/serve.go runs http.ListenAndServe), so
// there is no signal-driven graceful shutdown to hang this on; it is wired to
// the one orderly exit there is — serveApp returning — and exists for tests
// that build their own breaker instances.
func StopBreaker() {
	breaker.Close()
}
