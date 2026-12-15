package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestStatsRecordAndSnapshot(t *testing.T) {
	resetStatsForTest()
	req := &ChatRequest{Model: "xylem-auto-1.1", Source: "anthropic"}
	resp := &ChatResponse{
		Model: "m1",
		Usage: Usage{PromptTokens: 10, CompletionTokens: 5},
		Route: &RouteDecision{Provider: "p", Model: "m1"},
	}
	RecordRequest(req, resp, nil, 42*time.Millisecond)
	RecordRequest(req, nil, &BadRequestError{Message: "boom"}, 3*time.Millisecond)
	RecordRejected("openai", "curl", "", "invalid api key")

	s := GetStats()
	if s.Total != 3 || s.OK != 1 || s.Err != 2 {
		t.Fatalf("unexpected counters: %+v", s)
	}
	if s.ByClient["Claude Code"] != 0 && s.ByClient["curl"] != 1 {
		t.Fatalf("unexpected client counts: %+v", s.ByClient)
	}
	if s.BySource["anthropic"] != 2 || s.BySource["openai"] != 1 {
		t.Fatalf("unexpected source counts: %+v", s.BySource)
	}
	if s.ByModel["p/m1"] != 1 {
		t.Fatalf("unexpected model counts: %+v", s.ByModel)
	}
	if len(s.Recent) != 3 {
		t.Fatalf("want 3 recent logs, got %d", len(s.Recent))
	}
	// 最新在前
	if s.Recent[0].Status != "rejected" || s.Recent[2].Status != "ok" {
		t.Fatalf("recent order wrong: %+v", s.Recent)
	}
	ok := s.Recent[2]
	if ok.Provider != "p" || ok.Model != "m1" || ok.Requested != "xylem-auto-1.1" || ok.LatencyMs != 42 {
		t.Fatalf("route info not recorded: %+v", ok)
	}
	if ok.TokensIn != 10 || ok.TokensOut != 5 {
		t.Fatalf("tokens not recorded: %+v", ok)
	}
	resetStatsForTest()
}

func TestStatsRingBufferCaps(t *testing.T) {
	resetStatsForTest()
	for i := 0; i < maxRecentLogs+25; i++ {
		RecordRejected("openai", "curl", "", "x")
	}
	s := GetStats()
	if len(s.Recent) != maxRecentLogs {
		t.Fatalf("want recent capped at %d, got %d", maxRecentLogs, len(s.Recent))
	}
	if s.Total != int64(maxRecentLogs+25) {
		t.Fatalf("total should keep counting: %d", s.Total)
	}
	resetStatsForTest()
}

func TestCacheWindowWarning(t *testing.T) {
	const (
		reqs   = 20
		tokens = 100000
	)
	// 20 requests, 80% hit, 4 carry a session header → 80% missing.
	missing := cacheWindow{requests: reqs, promptTokens: tokens, cachedIn: 80000, withHeader: 4}
	cases := []struct {
		name      string
		row       string
		modelRow  bool
		baseURL   string
		window    cacheWindow
		want      string
		textHas   []string
		textLacks []string
	}{
		{
			name: "opencode missing header", row: "opencode", window: missing, want: cacheWarnSessionHeader,
			textHas:   []string{"opencode", "80%", "session_affinity_header", "x-opencode-session", "hermes-gateway"},
			textLacks: []string{"特征哈希"},
		},
		{
			name:   "opencode warm and headed",
			row:    "opencode",
			window: cacheWindow{requests: reqs, promptTokens: tokens, cachedIn: 96000, withHeader: reqs},
		},
		{
			name:   "opencode too few requests",
			row:    "opencode",
			window: cacheWindow{requests: 5, promptTokens: tokens, cachedIn: 1000},
		},
		{
			name: "base url host opencode.ai", row: "relay", baseURL: "https://opencode.ai/v1",
			window: missing, want: cacheWarnSessionHeader,
			textHas: []string{"relay", "session_affinity_header"},
		},
		{
			name: "bare opencode subdomain", row: "relay", baseURL: "go.opencode.ai",
			window: missing, want: cacheWarnSessionHeader,
		},
		{
			name: "lookalike host is not opencode", row: "relay",
			baseURL: "https://opencode.ai.example.com",
			window:  missing,
		},
		{
			name: "ha-gateway low hit", row: "ha-gateway",
			window:    cacheWindow{requests: reqs, promptTokens: tokens, cachedIn: 50000},
			want:      cacheWarnLowHit,
			textHas:   []string{"ha-gateway", "50%"},
			textLacks: []string{"session", "x-opencode-session"},
		},
		{
			name: "no cache fields observed", row: "deepseek",
			window: cacheWindow{requests: reqs, promptTokens: tokens},
		},
		{
			name: "opencode with no cache fields", row: "opencode",
			window: cacheWindow{requests: reqs, promptTokens: tokens},
		},
		{
			name: "model row opencode", row: "opencode/deepseek-v4.1-flash", modelRow: true,
			window: missing, want: cacheWarnSessionHeader,
			textHas: []string{"deepseek-v4.1-flash", "x-opencode-session"},
		},
		{
			name: "below token threshold", row: "opencode",
			window: cacheWindow{requests: reqs, promptTokens: tokens - 1, cachedIn: 1},
		},
		{
			name: "name case does not matter", row: "OpenCode", window: missing, want: cacheWarnSessionHeader,
		},
		{
			name: "exactly half the headers missing", row: "opencode",
			window: cacheWindow{requests: reqs, promptTokens: tokens, cachedIn: 80000, withHeader: 10},
			want:   cacheWarnSessionHeader,
		},
		{
			name: "headers mostly present", row: "opencode",
			window: cacheWindow{requests: reqs, promptTokens: tokens, cachedIn: 80000, withHeader: 11},
		},
		{
			name: "cache write alone still counts", row: "deepseek",
			window:    cacheWindow{requests: reqs, promptTokens: tokens, cacheWrite: 1000},
			want:      cacheWarnLowHit,
			textHas:   []string{"deepseek", "0%"},
			textLacks: []string{"session", "x-opencode-session"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, text := cacheRowWarning(tc.row, tc.baseURL, tc.modelRow, tc.window)
			if got != tc.want {
				t.Fatalf("warning = %q, want %q (text %q)", got, tc.want, text)
			}
			if tc.want == "" && text != "" {
				t.Fatalf("empty warning carried text %q", text)
			}
			low := strings.ToLower(text)
			for _, s := range tc.textHas {
				if !strings.Contains(text, s) && !strings.Contains(low, strings.ToLower(s)) {
					t.Fatalf("text %q missing %q", text, s)
				}
			}
			for _, s := range tc.textLacks {
				if strings.Contains(low, strings.ToLower(s)) {
					t.Fatalf("text %q contains %q", text, s)
				}
			}
		})
	}

	raw, err := json.Marshal(CacheStatView{Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "warning") {
		t.Fatalf("empty warning should be omitted: %s", raw)
	}
}

func TestAnnotateSkipsEmptyProvider(t *testing.T) {
	views := []CacheStatView{{Name: "opencode"}}
	logs := []RequestLog{
		{Provider: "", Model: "m", TokensIn: 100000, CachedIn: 1},
		{Provider: "opencode", Model: "m", TokensIn: 5000, CachedIn: 1, SessionHeader: "X-Opencode-Session"},
	}
	annotateCacheWarnings(views, logs, false, nil)
	if views[0].RecentRequests != 1 || views[0].HeaderRate != 1 || views[0].Warning != "" {
		t.Fatalf("empty provider leaked into the window: %+v", views[0])
	}
}

func TestStatsRecentWindowWarnsOpenCode(t *testing.T) {
	resetStatsForTest()
	defer resetStatsForTest()
	for i := 0; i < 20; i++ {
		hdr := ""
		if i < 4 {
			hdr = "X-Opencode-Session"
		}
		RecordRequest(&ChatRequest{Model: "auto", Source: "openai", SessionHeader: hdr}, &ChatResponse{
			Model: "deepseek-v4.1-flash",
			Usage: Usage{PromptTokens: 5000, CompletionTokens: 10, CachedTokens: 4000},
			Route: &RouteDecision{Provider: "opencode", Model: "deepseek-v4.1-flash"},
		}, nil, time.Millisecond)
	}
	s := GetStats()
	prov := findCacheRow(s.CacheByProvider, "opencode")
	model := findCacheRow(s.CacheByModel, "opencode/deepseek-v4.1-flash")
	if prov == nil || model == nil {
		t.Fatalf("missing rows: provider=%v model=%v", prov != nil, model != nil)
	}
	if prov.Warning != cacheWarnSessionHeader || model.Warning != cacheWarnSessionHeader {
		t.Fatalf("warnings: provider=%q model=%q", prov.Warning, model.Warning)
	}
	if prov.RecentRequests != 20 || prov.RecentPromptTokens != 100000 || prov.RecentCachedIn != 80000 {
		t.Fatalf("recent window: %+v", prov)
	}
	if prov.RecentHitRate < 0.799 || prov.RecentHitRate > 0.801 {
		t.Fatalf("recent hit rate %v", prov.RecentHitRate)
	}
	if prov.HeaderRate < 0.199 || prov.HeaderRate > 0.201 {
		t.Fatalf("header rate %v", prov.HeaderRate)
	}
	if prov.HitRate < 0.799 || prov.HitRate > 0.801 {
		t.Fatalf("cumulative hit rate changed: %v", prov.HitRate)
	}
	if !strings.Contains(model.WarningText, "deepseek-v4.1-flash") {
		t.Fatalf("model warning text: %q", model.WarningText)
	}
	if s.Recent[19].SessionHeader != "X-Opencode-Session" {
		t.Fatalf("inbound header not stored on the log: %+v", s.Recent[19])
	}
}

func TestSnapshotUsesRegistryBaseURL(t *testing.T) {
	resetStatsForTest()
	defer resetStatsForTest()
	registryMu.Lock()
	prev := registry
	registry = &ModelRegistry{Providers: map[string]*ProviderConfig{
		"relay": {Name: "relay", BaseURL: "https://api.opencode.ai/v1"},
	}}
	registryMu.Unlock()
	defer func() {
		registryMu.Lock()
		registry = prev
		registryMu.Unlock()
	}()

	for i := 0; i < 20; i++ {
		hdr := ""
		if i%5 == 0 {
			hdr = "X-Opencode-Session"
		}
		RecordRequest(&ChatRequest{Model: "auto", Source: "openai", SessionHeader: hdr}, &ChatResponse{
			Model: "m",
			Usage: Usage{PromptTokens: 5000, CachedTokens: 4000},
			Route: &RouteDecision{Provider: "relay", Model: "m"},
		}, nil, time.Millisecond)
	}
	row := findCacheRow(GetStats().CacheByProvider, "relay")
	if row == nil {
		t.Fatal("missing relay row")
	}
	if row.Warning != cacheWarnSessionHeader {
		t.Fatalf("registry base URL was not applied: warning=%q text=%q", row.Warning, row.WarningText)
	}
}

func findCacheRow(rows []CacheStatView, name string) *CacheStatView {
	for i := range rows {
		if rows[i].Name == name {
			return &rows[i]
		}
	}
	return nil
}
