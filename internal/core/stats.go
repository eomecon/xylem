package core

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/eomecon/xylem/internal/fsx"
)

// RequestLog records one request: which model the client asked for, where it was routed, and the outcome.
// Status=ok means the request reached the gateway and upstream handled it; error carries the reason.
type RequestLog struct {
	Time      string `json:"time"`
	Source    string `json:"source"` // openai / anthropic / responses
	Client    string `json:"client"` // Claude Code / Codex CLI / curl ... (detected from the User-Agent)
	UserAgent string `json:"user_agent,omitempty"`
	Requested string `json:"requested"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	TokensIn  int    `json:"tokens_in"`
	TokensOut int    `json:"tokens_out"`
	// CachedIn is the part of TokensIn served from the upstream prefix cache. 0 when the upstream
	// does not report it.
	CachedIn int `json:"cached_in,omitempty"`
	// CacheWrite is the part of TokensIn the upstream wrote into its cache on this request
	// (Anthropic cache_creation_input_tokens). Together with CachedIn it tells the two kinds of
	// miss apart: cached_in absent with cache_write > 0 is a local miss (the prefix was stored,
	// it just was not there yet), while both absent means the upstream reports no cache at all.
	CacheWrite int `json:"cache_write,omitempty"`
	// Intent is what auto selection classified the turn as (chat/code/reasoning/long).
	Intent string `json:"intent,omitempty"`
	// Score is the intent-weighted breakdown of the served model (nil for requests that never got
	// as far as a route pick, and for lines written before this was tracked).
	Score *ScoreBreakdown `json:"score,omitempty"`
	// Fallback explains a rerouted request: which upstreams were tried, why each was abandoned and
	// which one finally served it. Absent on the first attempt's success and on older lines, so
	// readers that do not know the field keep working.
	Fallback *FallbackTrace `json:"fallback,omitempty"`
	// Breaker is the loop-breaker rule that intercepted this request ("loop" when 4 consecutive
	// identical tool calls were detected). Empty when the breaker did not fire.
	Breaker string `json:"breaker,omitempty"`
	// KnowledgeInjected is how many historical fixes the gateway prepended to the
	// request before forwarding it. Absent/0 on requests with no tool error and on
	// lines written before this was tracked.
	KnowledgeInjected int `json:"knowledge_injected,omitempty"`
	// SessionHeader is the inbound session header name (for example
	// X-Opencode-Session). Empty when the client sent none. A random
	// x-opencode-session the gateway mints later for upstream is not recorded.
	SessionHeader string `json:"session_header,omitempty"`
}

// IntentStat aggregates one intent's traffic. Every ratio the console shows has its numerator here
// (tokens, cached tokens, errors) next to the denominator (requests), so a shift in the aggregate can
// be traced to the term that caused it instead of guessed from a single percentage.
type IntentStat struct {
	Requests     int64
	Errors       int64
	TokensIn     int64
	TokensOut    int64
	CachedIn     int64
	ScoreSamples int64
	ScoreSum     float64
}

// IntentStatView is the console-facing shape of IntentStat (AvgScore replaces the raw sum).
type IntentStatView struct {
	Requests     int64   `json:"requests"`
	Errors       int64   `json:"errors"`
	TokensIn     int64   `json:"tokens_in"`
	TokensOut    int64   `json:"tokens_out"`
	CachedIn     int64   `json:"cached_in"`
	ScoreSamples int64   `json:"score_samples"`
	AvgScore     float64 `json:"avg_score"`
}

// CacheStatView is one row of the per-provider / per-model cache breakdown.
// HitRate is cumulative cached_in / prompt_tokens; 0 when prompt_tokens is 0.
// CacheWrite is the total tokens written into the upstream cache on misses.
// The recent_* fields and HeaderRate cover only the in-memory recent window
// (statsRecent). Warning is empty, "session_header", or "low_hit".
type CacheStatView struct {
	Name               string  `json:"name"`
	Requests           int64   `json:"requests"`
	HitRequests        int64   `json:"hit_requests"`
	CachedIn           int64   `json:"cached_in"`
	CacheWrite         int64   `json:"cache_write"`
	PromptTokens       int64   `json:"prompt_tokens"`
	HitRate            float64 `json:"hit_rate"`
	RecentRequests     int     `json:"recent_requests"`
	RecentPromptTokens int     `json:"recent_prompt_tokens"`
	RecentCachedIn     int     `json:"recent_cached_in"`
	RecentCacheWrite   int     `json:"recent_cache_write"`
	RecentHitRate      float64 `json:"recent_hit_rate"`
	HeaderRate         float64 `json:"header_rate"`
	Warning            string  `json:"warning,omitempty"`
	WarningText        string  `json:"warning_text,omitempty"`
}

type StatsSnapshot struct {
	Total      int64            `json:"total"`
	OK         int64            `json:"ok"`
	Err        int64            `json:"err"`
	BySource   map[string]int64 `json:"by_source"`
	ByClient   map[string]int64 `json:"by_client"`
	ByProvider map[string]int64 `json:"by_provider"`
	ByModel    map[string]int64 `json:"by_model"`
	// Health carries the live per-model error rate and latency estimate that auto selection uses to
	// order candidates. Empty until the first requests land.
	Health map[string]HealthView `json:"health"`
	// ByIntent shows how auto selection classified recent traffic (chat/code/reasoning/long).
	ByIntent map[string]int64 `json:"by_intent"`
	// IntentStats carries the numerators behind by_intent: tokens, cache hits, errors and the average
	// winning score per intent.
	IntentStats map[string]IntentStatView `json:"intent_stats"`
	// CacheByProvider and CacheByModel break down cache performance per provider and per model.
	// Aggregated at read time from the in-memory counters; no extra persistence.
	CacheByProvider []CacheStatView `json:"cache_by_provider"`
	CacheByModel    []CacheStatView `json:"cache_by_model"`
	Recent          []RequestLog    `json:"recent"`
}

// HealthView is the console-facing shape of one model's live health.
type HealthView struct {
	Requests  int64   `json:"requests"`
	Errors    int64   `json:"errors"`
	ErrorRate float64 `json:"error_rate"`
	LatencyMs int64   `json:"latency_ms"`
	Healthy   bool    `json:"healthy"`
	// CooldownUntil is when the model's cooldown expires (nil if not cooling down).
	CooldownUntil *time.Time `json:"cooldown_until,omitempty"`
	// CooldownLevel is which tier the model is at (0 = not cooling, 1-7 = tier).
	CooldownLevel int `json:"cooldown_level,omitempty"`
	// HardReason is the reason for hard cooldown (401/403/429/402), empty if not applicable.
	HardReason string `json:"hard_reason,omitempty"`
}

const (
	maxRecentLogs = 200
	// The stats file is append-only JSON Lines. It is trimmed on load and again
	// when an append pushes it past maxStatsLines, so a long-running process
	// cannot grow the file without bound.
	maxStatsLines = 5000
	trimStatsTo   = 2000
	// statsReadChunk is how many bytes of the tail are read back on load. A
	// record is ~270 bytes, so this covers far more lines than trimStatsTo
	// while staying a fixed-size read instead of slurping the whole file.
	statsReadChunk = 1 << 20
	// statsWriteChunk is how many bytes of the tail are kept when the file is
	// rewritten after exceeding maxStatsLines.
	statsWriteChunk = 512 << 10
)

// cacheAcc accumulates cache tokens for one provider or provider/model bucket.
type cacheAcc struct {
	requests     int64
	hitRequests  int64 // requests where cached_in > 0
	cachedIn     int64
	cacheWrite   int64
	promptTokens int64
}

var (
	statsOnce   sync.Once
	statsFileMu sync.Mutex
	statsOut    *os.File
	// statsLines counts the lines currently in the ledger file. It is the
	// rotation trigger: an append that pushes the count past maxStatsLines
	// rewrites the file with its tail.
	statsLines  int64
	statsMu     sync.Mutex
	statsTotal  int64
	statsOK     int64
	statsErr    int64
	statsSource = map[string]int64{}
	statsClient = map[string]int64{}
	statsProv   = map[string]int64{}
	statsModel  = map[string]int64{}
	statsIntent = map[string]int64{}
	intentStats = map[string]*IntentStat{}
	// cacheByProv and cacheByModel aggregate cache tokens per provider and per provider/model.
	cacheByProv  = map[string]*cacheAcc{}
	cacheByModel = map[string]*cacheAcc{}
	statsRecent  []RequestLog
	// fallbacks accumulates the reroute counters (see FallbackReport).
	fallbacks = newFallbackAgg()
)

// fallbackAgg tallies the reroute outcomes of every recorded request.
type fallbackAgg struct {
	requests int64
	served   int64
	failed   int64
	reroutes int64
	byReason map[string]int64
	byTarget map[string]int64
}

func newFallbackAgg() *fallbackAgg {
	return &fallbackAgg{byReason: map[string]int64{}, byTarget: map[string]int64{}}
}

// add folds one request's trace into the counters.
func (a *fallbackAgg) add(t *FallbackTrace) {
	if t == nil || len(t.Attempts) == 0 {
		return
	}
	a.requests++
	if t.Served != "" {
		a.served++
	} else {
		a.failed++
	}
	a.reroutes += int64(t.Reroutes)
	for _, att := range t.Attempts {
		a.byReason[string(att.Reason)]++
		a.byTarget[att.Provider+"/"+att.Model]++
	}
}

func recordStat(l RequestLog) {
	ensureStats()
	statsMu.Lock()
	applyStatLocked(l)
	statsMu.Unlock()
	appendStat(l)
}

// applyStatLocked updates counters and the recent ring; the caller holds statsMu.
func applyStatLocked(l RequestLog) {
	statsTotal++
	if l.Status == "ok" {
		statsOK++
	} else {
		statsErr++
	}
	src := l.Source
	if src == "" {
		src = "unknown"
	}
	statsSource[src]++
	client := l.Client
	if client == "" {
		client = "unknown"
	}
	statsClient[client]++
	if l.Provider != "" {
		statsProv[l.Provider]++
	}
	if l.Model != "" {
		statsModel[l.Provider+"/"+l.Model]++
	}
	if l.Intent != "" {
		statsIntent[l.Intent]++
		s := intentStats[l.Intent]
		if s == nil {
			s = &IntentStat{}
			intentStats[l.Intent] = s
		}
		s.Requests++
		s.TokensIn += int64(l.TokensIn)
		s.TokensOut += int64(l.TokensOut)
		s.CachedIn += int64(l.CachedIn)
		if l.Status != "ok" {
			s.Errors++
		}
		if l.Score != nil {
			s.ScoreSum += l.Score.Score
			s.ScoreSamples++
		}
	}
	// Cache breakdown by provider and by provider/model.
	if l.Provider != "" {
		ca := cacheByProv[l.Provider]
		if ca == nil {
			ca = &cacheAcc{}
			cacheByProv[l.Provider] = ca
		}
		ca.requests++
		ca.promptTokens += int64(l.TokensIn)
		ca.cachedIn += int64(l.CachedIn)
		ca.cacheWrite += int64(l.CacheWrite)
		if l.CachedIn > 0 {
			ca.hitRequests++
		}
	}
	if l.Provider != "" && l.Model != "" {
		key := l.Provider + "/" + l.Model
		ca := cacheByModel[key]
		if ca == nil {
			ca = &cacheAcc{}
			cacheByModel[key] = ca
		}
		ca.requests++
		ca.promptTokens += int64(l.TokensIn)
		ca.cachedIn += int64(l.CachedIn)
		ca.cacheWrite += int64(l.CacheWrite)
		if l.CachedIn > 0 {
			ca.hitRequests++
		}
	}
	statsRecent = append(statsRecent, RequestLog{})
	copy(statsRecent[1:], statsRecent[:len(statsRecent)-1])
	statsRecent[0] = l
	if len(statsRecent) > maxRecentLogs {
		statsRecent = statsRecent[:maxRecentLogs]
	}
	fallbacks.add(l.Fallback)
	budgetAdd(l)
}

// ensureStats loads stats.jsonl once and opens it for appending.
func ensureStats() {
	statsOnce.Do(func() {
		loadStats()
		statsFileMu.Lock()
		defer statsFileMu.Unlock()
		path := StatsPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
			if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
				statsOut = f
			}
		}
	})
}

// loadStats replays the JSONL file into the in-memory counters and recent list.
// Only the tail of the file is read: the file is append-only and a long-running
// process may have grown it past what the counters need, so reading the whole
// file (and then splitting it) would cost memory proportional to uptime.
func loadStats() {
	path := StatsPath()
	lines := readStatsTail(path)
	if len(lines) == 0 {
		return
	}
	trimmed := false
	if len(lines) > maxStatsLines {
		lines = lines[len(lines)-trimStatsTo:]
		trimmed = true
	}
	statsMu.Lock()
	for _, l := range lines {
		var rl RequestLog
		if json.Unmarshal([]byte(l), &rl) != nil {
			continue
		}
		applyStatLocked(rl)
	}
	statsMu.Unlock()
	statsFileMu.Lock()
	statsLines = int64(len(lines))
	statsFileMu.Unlock()
	if trimmed {
		rewriteStats(path, lines)
	}
}

// readStatsTail returns the last complete JSON lines of the stats file, capped
// at statsReadChunk bytes. A partial first line (the file was appended to
// while being read) is dropped.
func readStatsTail(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil
	}
	size := info.Size()
	readLen := int64(statsReadChunk)
	offset := int64(0)
	if size > readLen {
		offset = size - readLen
	}
	buf := make([]byte, size-offset)
	if _, err := f.ReadAt(buf, offset); err != nil && len(buf) == 0 {
		return nil
	}

	text := string(buf)
	if offset > 0 {
		// The chunk starts mid-file: the first line is probably truncated.
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		} else {
			return nil
		}
	}
	lines := []string{}
	for _, raw := range strings.Split(text, "\n") {
		if l := strings.TrimSpace(raw); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// rewriteStats replaces the stats file with the given lines (already trimmed to
// the wanted count). The write is atomic so a crash cannot leave a half file.
func rewriteStats(path string, lines []string) {
	data := []byte(strings.Join(lines, "\n") + "\n")
	_ = fsx.WriteFileAtomic(path, data, 0o600)
}

// appendStat appends one record as a single JSON line. When the file grows
// past maxStatsLines it is rewritten with the tail, so a long-running process
// does not keep an ever-growing ledger on disk.
func appendStat(l RequestLog) {
	statsFileMu.Lock()
	defer statsFileMu.Unlock()
	if statsOut == nil {
		return
	}
	data, err := json.Marshal(l)
	if err != nil {
		return
	}
	_, _ = statsOut.Write(append(data, '\n'))
	statsLines++
	if statsLines > maxStatsLines {
		trimStatsFile()
	}
}

// trimStatsFile rewrites the ledger with its last trimStatsTo lines and resets
// the in-memory counter. The caller holds statsFileMu.
func trimStatsFile() {
	path := StatsPath()
	lines := readStatsTail(path)
	if len(lines) > trimStatsTo {
		lines = lines[len(lines)-trimStatsTo:]
	}
	rewriteStats(path, lines)
	statsLines = int64(len(lines))
	// Reopen for append: the old file handle points at the replaced inode.
	if statsOut != nil {
		_ = statsOut.Close()
		statsOut = nil
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		statsOut = f
	}
}

// RecordRequest records one chat request that went through the gateway (success or failure).
func RecordRequest(req *ChatRequest, resp *ChatResponse, err error, d time.Duration) {
	l := RequestLog{
		Time:      time.Now().Format("2006-01-02 15:04:05"),
		LatencyMs: d.Milliseconds(),
		Status:    "ok",
	}
	if req != nil {
		l.Source = req.Source
		l.Client = req.Client
		l.Requested = req.Model
		if l.Requested == "" {
			l.Requested = "auto"
		}
		l.Intent = req.Intent
	}
	if resp != nil {
		if resp.Route != nil {
			l.Provider = resp.Route.Provider
			l.Model = resp.Route.Model
			score := resp.Route.Score
			l.Score = &score
		}
		if l.Model == "" {
			l.Model = resp.Model
		}
		l.TokensIn = resp.Usage.PromptTokens
		l.TokensOut = resp.Usage.CompletionTokens
		l.CachedIn = resp.Usage.CachedTokens
		l.CacheWrite = resp.Usage.CacheWriteTokens
	}
	if err != nil {
		l.Status = "error"
		l.Error = err.Error()
	}
	if req != nil && req.Fallback != nil && !req.Fallback.empty() {
		l.Fallback = req.Fallback
	}
	if req != nil && req.Breaker != "" {
		l.Breaker = req.Breaker
	}
	if req != nil {
		l.KnowledgeInjected = req.KnowledgeInjected
		l.SessionHeader = req.SessionHeader
	}
	recordStat(l)
}

// RecordRejected records a request rejected by the gateway itself (auth failure, invalid body, etc.).
func RecordRejected(source, client, requested, reason string) {
	if requested == "" {
		requested = "-"
	}
	recordStat(RequestLog{
		Time:      time.Now().Format("2006-01-02 15:04:05"),
		Source:    source,
		Client:    client,
		Requested: requested,
		Status:    "rejected",
		Error:     reason,
	})
}

// FallbackReasonView pairs a reason code with its localized label, so a CLI or a script that
// calls /api/fallback does not have to carry its own translation table.
type FallbackReasonView struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Count int64  `json:"count"`
}

// FallbackReport is the /api/fallback payload: how often requests had to change upstream, why,
// and which upstreams absorbed them. Everything here is counted from the ledger, so it survives a
// restart exactly as far as stats.jsonl does.
type FallbackReport struct {
	Requests    int64            `json:"requests"`
	Served      int64            `json:"served"`
	Failed      int64            `json:"failed"`
	Reroutes    int64            `json:"reroutes"`
	MaxReroutes int              `json:"max_reroutes"`
	ByReason    map[string]int64 `json:"by_reason"`
	ByTarget    map[string]int64 `json:"by_target"`
	Recent      []RequestLog     `json:"recent"`
	Budget      []BudgetView     `json:"budget"`
}

// GetFallbackReport snapshots the reroute counters and the last few requests that needed a
// reroute. maxRecent caps how many per-request traces are returned; the aggregate is complete.
func GetFallbackReport(maxRecent int) FallbackReport {
	ensureStats()
	statsMu.Lock()
	report := FallbackReport{
		Requests: fallbacks.requests,
		Served:   fallbacks.served,
		Failed:   fallbacks.failed,
		Reroutes: fallbacks.reroutes,
		ByReason: make(map[string]int64, len(fallbacks.byReason)),
		ByTarget: make(map[string]int64, len(fallbacks.byTarget)),
	}
	for k, v := range fallbacks.byReason {
		report.ByReason[k] = v
	}
	for k, v := range fallbacks.byTarget {
		report.ByTarget[k] = v
	}
	report.Recent = []RequestLog{}
	for _, l := range statsRecent {
		if l.Fallback == nil || len(l.Fallback.Attempts) == 0 {
			continue
		}
		report.Recent = append(report.Recent, l)
		if maxRecent > 0 && len(report.Recent) >= maxRecent {
			break
		}
	}
	statsMu.Unlock()

	if reg := loadRegistry(); reg != nil {
		report.MaxReroutes = reg.maxReroutes()
		report.Budget = reg.budgetViews()
	}
	return report
}

// clientRule maps User-Agent fragments to a display name. The first match
// rule wins, so product tokens are listed before the generic SDK/HTTP ones: a
// UA that carries both "claude-cli" and "openai/" is Claude Code, not an SDK.
type clientRule struct {
	name    string
	needles []string
	prefix  bool // the UA must start with the needle instead of contain it
}

var clientRules = []clientRule{
	{name: "Claude Code", needles: []string{"claude-cli", "claude-code"}},
	{name: "Codex CLI", needles: []string{"codex"}},
	{name: "Hermes Agent", needles: []string{"hermes-agent", "hermes/"}},
	{name: "OpenCode", needles: []string{"opencode"}},
	{name: "omp", needles: []string{"omp/"}, prefix: true},
	{name: "Cursor", needles: []string{"cursor"}},
	{name: "Windsurf", needles: []string{"windsurf"}},
	{name: "Cline", needles: []string{"cline"}},
	{name: "Continue", needles: []string{"continue"}},
	{name: "Aider", needles: []string{"aider"}},
	{name: "xylem CLI", needles: []string{"xylem-cli"}},
	{name: "OpenAI SDK", needles: []string{"openai-python", "openai/"}},
	{name: "Anthropic SDK", needles: []string{"anthropic-python", "anthropic/"}},
	{name: "curl", needles: []string{"curl"}},
	{name: "HTTP client", needles: []string{"python-requests", "httpx", "go-http-client"}},
}

// DetectClient identifies the client type from the User-Agent, returning a display name and the raw UA.
func DetectClient(r *http.Request) (name, ua string) {
	if r == nil {
		return "", ""
	}
	ua = strings.TrimSpace(r.Header.Get("User-Agent"))
	low := strings.ToLower(ua)
	if low == "" {
		return "unknown", ""
	}
	for _, rule := range clientRules {
		for _, needle := range rule.needles {
			if rule.prefix && strings.HasPrefix(low, needle) {
				return rule.name, ua
			}
			if !rule.prefix && strings.Contains(low, needle) {
				return rule.name, ua
			}
		}
	}
	if i := strings.IndexByte(ua, ' '); i > 0 {
		return ua[:minInt(i, 32)], ua
	}
	return ua[:minInt(len(ua), 32)], ua
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// GetStats returns cumulative counters and recent request logs.
func GetStats() StatsSnapshot {
	ensureStats()
	// Read base URLs before statsMu. Request handling holds the registry lock
	// and records stats only after releasing it, so this order does not invert.
	bases := providerBaseURLs()
	statsMu.Lock()
	defer statsMu.Unlock()
	cp := func(m map[string]int64) map[string]int64 {
		out := make(map[string]int64, len(m))
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	intentViews := make(map[string]IntentStatView, len(intentStats))
	for k, s := range intentStats {
		view := IntentStatView{
			Requests:     s.Requests,
			Errors:       s.Errors,
			TokensIn:     s.TokensIn,
			TokensOut:    s.TokensOut,
			CachedIn:     s.CachedIn,
			ScoreSamples: s.ScoreSamples,
		}
		if s.ScoreSamples > 0 {
			view.AvgScore = s.ScoreSum / float64(s.ScoreSamples)
		}
		intentViews[k] = view
	}
	recent := make([]RequestLog, len(statsRecent))
	copy(recent, statsRecent)
	cacheProvViews := buildCacheViews(cacheByProv)
	cacheModelViews := buildCacheViews(cacheByModel)
	annotateCacheWarnings(cacheProvViews, statsRecent, false, bases)
	annotateCacheWarnings(cacheModelViews, statsRecent, true, bases)
	var health map[string]HealthView
	if reg := loadRegistry(); reg != nil {
		raw := reg.getHealthStats()
		health = make(map[string]HealthView, len(raw))
		for k, v := range raw {
			healthy := v.RequestCount < healthMinSamples || v.ErrorRate <= healthMaxErrorRate
			hv := HealthView{
				Requests:  v.RequestCount,
				Errors:    v.ErrorCount,
				ErrorRate: v.ErrorRate,
				LatencyMs: v.LatencyMs,
				Healthy:   healthy,
			}
			// Add cooldown info if present
			if cd := reg.getCooldownInfo(k); cd != nil {
				hv.CooldownUntil = cd.Until
				hv.CooldownLevel = cd.Level
				hv.HardReason = cd.HardReason
			}
			health[k] = hv
		}
	}
	return StatsSnapshot{
		Total:           statsTotal,
		OK:              statsOK,
		Err:             statsErr,
		BySource:        cp(statsSource),
		ByClient:        cp(statsClient),
		ByProvider:      cp(statsProv),
		ByModel:         cp(statsModel),
		Health:          health,
		ByIntent:        cp(statsIntent),
		IntentStats:     intentViews,
		CacheByProvider: cacheProvViews,
		CacheByModel:    cacheModelViews,
		Recent:          recent,
	}
}

// buildCacheViews converts the internal cacheAcc map into a sorted slice of CacheStatView.
// Sorted by requests descending so the frontend can show the busiest buckets first.
func buildCacheViews(m map[string]*cacheAcc) []CacheStatView {
	out := make([]CacheStatView, 0, len(m))
	for name, ca := range m {
		var hitRate float64
		if ca.promptTokens > 0 {
			hitRate = float64(ca.cachedIn) / float64(ca.promptTokens)
		}
		out = append(out, CacheStatView{
			Name:         name,
			Requests:     ca.requests,
			HitRequests:  ca.hitRequests,
			CachedIn:     ca.cachedIn,
			CacheWrite:   ca.cacheWrite,
			PromptTokens: ca.promptTokens,
			HitRate:      hitRate,
		})
	}
	// Sort by requests descending.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Requests > out[j-1].Requests; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Recent-window cache warnings. Cumulative hit rate is diluted by traffic from
// before a client fix, so the warning looks only at statsRecent.
const (
	cacheWarnMinRequests     = 20
	cacheWarnMinPromptTokens = 100000
	cacheWarnOpenCodeHit     = 0.90
	cacheWarnMissingHeader   = 0.50
	cacheWarnLowHitRate      = 0.60
)

const (
	cacheWarnSessionHeader = "session_header"
	cacheWarnLowHit        = "low_hit"
)

// cacheWindow is one provider's or model's slice of the recent request window.
type cacheWindow struct {
	requests     int
	promptTokens int
	cachedIn     int
	cacheWrite   int
	withHeader   int
}

func (w cacheWindow) hitRate() float64 {
	if w.promptTokens <= 0 {
		return 0
	}
	return float64(w.cachedIn) / float64(w.promptTokens)
}

func (w cacheWindow) headerRate() float64 {
	if w.requests <= 0 {
		return 0
	}
	return float64(w.withHeader) / float64(w.requests)
}

// isOpenCodeRelay reports whether traffic for this provider is an OpenCode relay.
// provider is the provider name. baseURL is that provider's base URL or a bare
// host; empty means judge by name only. opencode.ai and its subdomains count.
func isOpenCodeRelay(provider, baseURL string) bool {
	if strings.EqualFold(provider, "opencode") {
		return true
	}
	host := hostOfBase(baseURL)
	if host == "" {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host == "opencode.ai" || strings.HasSuffix(host, ".opencode.ai")
}

// hostOfBase returns the host of a base URL or a bare host[:port][/path].
func hostOfBase(baseURL string) string {
	s := strings.TrimSpace(baseURL)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func cacheKeyProvider(name string, modelRow bool) string {
	if !modelRow {
		return name
	}
	if i := strings.IndexByte(name, '/'); i > 0 {
		return name[:i]
	}
	return name
}

func cacheKeySubject(name string, modelRow bool) string {
	if !modelRow {
		return name
	}
	if i := strings.IndexByte(name, '/'); i >= 0 && i+1 < len(name) {
		return name[i+1:]
	}
	return name
}

func formatCachePct(rate float64) string {
	return fmt.Sprintf("%d%%", int(math.Round(rate*100)))
}

// decideCacheWarning classifies one recent window.
// provider is the provider name (the provider segment of a model row).
// subject is the name written into the warning (provider name, or model name).
// baseURL is that provider's base URL or host; empty means name-only.
// A window that has not observed cache tokens is not warned: the upstream may
// not report a cache at all. OpenCode that already matches session_header does
// not also match low_hit.
func decideCacheWarning(provider, subject, baseURL string, w cacheWindow) (string, string) {
	if w.requests < cacheWarnMinRequests || w.promptTokens < cacheWarnMinPromptTokens {
		return "", ""
	}
	if w.cachedIn == 0 && w.cacheWrite == 0 {
		return "", ""
	}
	hit := w.hitRate()
	if isOpenCodeRelay(provider, baseURL) {
		missing := 1 - w.headerRate()
		if hit < cacheWarnOpenCodeHit && missing >= cacheWarnMissingHeader {
			return cacheWarnSessionHeader, fmt.Sprintf(
				"%s 最近缓存命中率 %s，无会话头的请求占 %s。Hermes 的 providers.xylem 要有 session_affinity_header: x-opencode-session，改完需重启 hermes-gateway。",
				subject, formatCachePct(hit), formatCachePct(missing))
		}
		return "", ""
	}
	if (w.cachedIn > 0 || w.cacheWrite > 0) && hit < cacheWarnLowHitRate {
		return cacheWarnLowHit, fmt.Sprintf("%s 最近缓存命中率 %s。", subject, formatCachePct(hit))
	}
	return "", ""
}

// cacheRowWarning is decideCacheWarning for a cache table row. name is the
// provider, or provider/model when modelRow is set.
func cacheRowWarning(name, baseURL string, modelRow bool, w cacheWindow) (string, string) {
	return decideCacheWarning(cacheKeyProvider(name, modelRow), cacheKeySubject(name, modelRow), baseURL, w)
}

// providerBaseURLs snapshots provider name → base URL. A missing registry
// yields nil, and the warning then judges by name only.
func providerBaseURLs() map[string]string {
	reg := loadRegistry()
	if reg == nil {
		return nil
	}
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	if len(reg.Providers) == 0 {
		return nil
	}
	out := make(map[string]string, len(reg.Providers))
	for name, p := range reg.Providers {
		if p == nil {
			continue
		}
		out[name] = p.BaseURL
	}
	return out
}

// annotateCacheWarnings fills the recent-window fields on views from recent.
// modelRow selects the provider/model key. Empty providers are skipped.
// bases maps a provider name to its base URL; a missing entry is name-only.
func annotateCacheWarnings(views []CacheStatView, recent []RequestLog, modelRow bool, bases map[string]string) {
	acc := make(map[string]*cacheWindow, len(views))
	for i := range recent {
		l := &recent[i]
		if l.Provider == "" {
			continue
		}
		key := l.Provider
		if modelRow {
			if l.Model == "" {
				continue
			}
			key = l.Provider + "/" + l.Model
		}
		w := acc[key]
		if w == nil {
			w = &cacheWindow{}
			acc[key] = w
		}
		w.requests++
		w.promptTokens += l.TokensIn
		w.cachedIn += l.CachedIn
		w.cacheWrite += l.CacheWrite
		if l.SessionHeader != "" {
			w.withHeader++
		}
	}
	for i := range views {
		v := &views[i]
		w := cacheWindow{}
		if got := acc[v.Name]; got != nil {
			w = *got
		}
		provider := cacheKeyProvider(v.Name, modelRow)
		base := ""
		if bases != nil {
			base = bases[provider]
		}
		v.RecentRequests = w.requests
		v.RecentPromptTokens = w.promptTokens
		v.RecentCachedIn = w.cachedIn
		v.RecentCacheWrite = w.cacheWrite
		v.RecentHitRate = w.hitRate()
		v.HeaderRate = w.headerRate()
		v.Warning, v.WarningText = decideCacheWarning(provider, cacheKeySubject(v.Name, modelRow), base, w)
	}
}
