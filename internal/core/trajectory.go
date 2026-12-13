package core

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eomecon/xylem/internal/fsx"
)

// Trajectory capture: the "process" ledger that sits next to the request
// ledger (stats.jsonl). stats answers "who used which model and how many
// tokens"; trajectory answers "what did the agent actually do, and what fixed
// the failed command".
//
// The design (docs/design/trajectory-store.md) makes the file the source of
// truth and SurrealDB a projection of it. This file owns the file side:
//
//   - one line per request (a "turn") appended to trajectory.jsonl
//   - a step_event per tool call, written with outcome=pending
//   - on the NEXT request, role=tool messages are matched back to the pending
//     step_event by tool_call_id, so exit_code / stderr_summary / outcome are
//     backfilled. Without this backfill a step_event never learns its result,
//     and solved_by could never be derived.
//
// Everything here is strictly side-path: it is gated behind
// trajectory.enable (default on since 2.9.0) and a disk failure only logs a
// warning — the forwarded request is never blocked or failed.

// TrajectoryConfig is the config.json "trajectory" section. Enable is a pointer
// so "not written" (nil) means the documented default — on since 2.9.0 — while
// an explicit false still turns capture off. A plain bool cannot tell the two
// apart, and defaulting on would then rewrite the operator's false on the next
// save (the same contract as storage.surrealdb.enable).
type TrajectoryConfig struct {
	Enable        *bool    `json:"enable,omitempty"`
	EnableRepos   []string `json:"enable_repos,omitempty"`
	ExcludeRepos  []string `json:"exclude_repos,omitempty"`
	RetentionDays int      `json:"retention_days,omitempty"`
}

// defaultTrajectoryRetentionDays is how long a turn stays readable in the WAL.
const defaultTrajectoryRetentionDays = 14

// DefaultTrajectoryConfig is the documented default: on, two weeks of history.
func DefaultTrajectoryConfig() TrajectoryConfig {
	on := true
	return TrajectoryConfig{Enable: &on, RetentionDays: defaultTrajectoryRetentionDays}
}

// IsEnabled resolves the master switch (nil = the documented default, on).
func (c TrajectoryConfig) IsEnabled() bool { return c.Enable == nil || *c.Enable }

// RetentionDaysOrDefault resolves retention_days: <=0 means "not set", which is
// the documented 14 days. A stall value is a typo, not a request to keep
// forever, so it does not turn retention off.
func (c TrajectoryConfig) RetentionDaysOrDefault() int {
	if c.RetentionDays <= 0 {
		return defaultTrajectoryRetentionDays
	}
	return c.RetentionDays
}

// TurnSummary is one compressed turn of the message chain: role, the first
// few hundred characters, and the tool call names/hashes. Full text stays in
// the WAL file and is pruned by retention; the projection only needs this.
type TurnSummary struct {
	Turn      int               `json:"turn"`
	Role      string            `json:"role"`
	Content   string            `json:"content"`
	ToolCalls []ToolCallSummary `json:"tool_calls,omitempty"`
}

// ToolCallSummary keeps a tool call's shape without its (possibly huge)
// arguments: the name plus the normalized-argument hash.
type ToolCallSummary struct {
	Name     string `json:"name"`
	ArgsHash string `json:"args_hash"`
}

// StepEvent is one tool call and, once the result arrives in the next
// request, its outcome.
type StepEvent struct {
	TrajectoryID  string `json:"trajectory_id"`
	Turn          int    `json:"turn"`
	Index         int    `json:"index"`
	ToolCallID    string `json:"tool_call_id,omitempty"`
	ToolName      string `json:"tool_name"`
	Command       string `json:"command,omitempty"`
	ArgsHash      string `json:"args_hash"`
	ExitCode      *int   `json:"exit_code,omitempty"`
	StderrSummary string `json:"stderr_summary,omitempty"`
	Outcome       string `json:"outcome"` // ok / failed / pending
}

// TrajectoryRecord is one line of trajectory.jsonl: a single request's turn
// within a session, plus the step events it created (Steps) and the pending
// step events it backfilled (Backfills).
type TrajectoryRecord struct {
	TrajectoryID string        `json:"trajectory_id"`
	SessionID    string        `json:"session_id"`
	RepoHash     string        `json:"repo_hash"`
	Client       string        `json:"client"`
	Model        string        `json:"model"`
	Status       string        `json:"status"` // success / failed / aborted
	Turn         int           `json:"turn"`
	TotalTokens  int           `json:"total_tokens"`
	StartedAt    string        `json:"started_at"`
	EndedAt      string        `json:"ended_at,omitempty"`
	Turns        []TurnSummary `json:"turns,omitempty"`
	Steps        []StepEvent   `json:"steps,omitempty"`
	Backfills    []StepEvent   `json:"backfills,omitempty"`
}

const (
	// trajTimeLayout is what this process writes: RFC3339, so the zone travels
	// with the value and a container migration or DST change cannot shift it.
	// Rows written before this change carried local wall-clock with no zone; the
	// read side (store.parseTrajTime) still accepts that legacy shape.
	trajTimeLayout = time.RFC3339
	// maxTurnChars / maxStderrChars are the compression caps from the design.
	maxTurnChars   = 200
	maxStderrChars = 500
	// trajSessionIdle evicts sessions nobody has touched for a while.
	trajSessionIdle = 30 * time.Minute
)

var (
	exitCodeRe  = regexp.MustCompile(`(?i)(?:exit code|exit status)[:\s]*(-?\d+)`)
	secretToken = regexp.MustCompile(`sk-[A-Za-z0-9_\-]{6,}`)

	// classifyToolResult signals. A bare "error" substring was wrong: "no error
	// occurred", "0 errors found" and "error handling complete" all matched it.
	// The real signal is a line that STARTS with error: (what go/git/rg print)
	// plus the explicit failure words below.
	toolErrorLineRe = regexp.MustCompile(`(?mi)^\s*error:\s*\S`)
	panicRe         = regexp.MustCompile(`(?mi)^\s*(?:panic|fatal):\s`)
	failureWordRe   = regexp.MustCompile(`(?i)\b(?:failed|failing|failure)\b`)
	// negatedFailureRe strips the success phrasings before the failure words are
	// matched: "0 errors found", "no error occurred", "no tests failed".
	negatedFailureRe = regexp.MustCompile(`(?i)\b(?:no|zero|0)\s+(?:(?:tests?|errors?|failures?)\s+)?(?:errors?|failures?|fail(?:ed|ing)?)\b`)

	trajFileMu sync.Mutex

	trajSessions sync.Map // session_id -> *trajSession
)

// trajSession is the in-memory identity of one agent session. It survives
// across requests so the turn counter keeps climbing and pending step events
// can be matched by tool_call_id when their results arrive.
type trajSession struct {
	mu           sync.Mutex
	trajectoryID string
	sessionID    string
	startedAt    time.Time
	turn         int
	pending      map[string]StepEvent // tool_call_id -> step awaiting its result
	lastSeen     time.Time
}

// TrajectoryPath returns the JSONL file holding the trajectory WAL.
func TrajectoryPath() string {
	if p := os.Getenv("XYLEM_TRAJECTORY"); p != "" {
		return p
	}
	return filepath.Join(ConfigDir(), "trajectory.jsonl")
}

// TrajectoryEnabled reports whether trajectory capture is on for this gateway.
// An omitted trajectory.enable means on (the documented default).
func TrajectoryEnabled() bool {
	reg := CurrentRegistry()
	if reg == nil {
		return DefaultTrajectoryConfig().IsEnabled()
	}
	return reg.TrajectoryConfig().IsEnabled()
}

// TrajectoryConfig returns the trajectory section snapshot (lock-free copy).
func (r *ModelRegistry) TrajectoryConfig() TrajectoryConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.Trajectory
}

// CurrentTrajectoryConfig returns the installed registry's trajectory section,
// or the documented default when no registry is configured (tests, first boot).
func CurrentTrajectoryConfig() TrajectoryConfig {
	reg := CurrentRegistry()
	if reg == nil {
		return DefaultTrajectoryConfig()
	}
	return reg.TrajectoryConfig()
}

// trajTxn is one request's pending trajectory write. beginTrajectory returns
// nil when the feature is off, which keeps every call site a nil-safe no-op.
type trajTxn struct {
	sess         *trajSession
	sessionID    string
	trajectoryID string
	turn         int
	startedAt    time.Time
	backfills    []StepEvent
}

// beginTrajectory starts a trajectory turn for req, or returns nil when the
// feature is disabled, the repo is filtered out, or req is nil.
func beginTrajectory(req *ChatRequest) *trajTxn {
	if req == nil || !TrajectoryEnabled() {
		return nil
	}
	if !repoAllowed() {
		return nil
	}
	sid := sessionIDFor(req)
	if sid == "" {
		// No session identity: give this request its own one-off trajectory so
		// it still lands in the WAL, just without cross-turn chaining.
		sid = "req-" + randomHex()
	}
	sess := getOrCreateTrajSession(sid)
	sess.mu.Lock()
	defer sess.mu.Unlock()
	sess.turn++
	sess.lastSeen = time.Now()
	backfills := sess.backfillLocked(req.Messages)
	return &trajTxn{
		sess:         sess,
		sessionID:    sid,
		trajectoryID: sess.trajectoryID,
		turn:         sess.turn,
		startedAt:    time.Now(),
		backfills:    backfills,
	}
}

// record finishes a turn from a one-shot response.
func (t *trajTxn) record(req *ChatRequest, resp *ChatResponse, err error) {
	if t == nil {
		return
	}
	model := ""
	content := ""
	var calls []ToolCall
	tokens := 0
	if req != nil {
		model = req.Model
	}
	if resp != nil {
		if resp.Model != "" {
			model = resp.Model
		}
		if len(resp.Choices) > 0 {
			content = resp.Choices[0].Message.Content
			calls = resp.Choices[0].Message.ToolCalls
		}
		tokens = resp.Usage.TotalTokens
	}
	t.finish(req, model, content, calls, tokens, err)
}

// recordStream finishes a turn from a streamed response. Tool calls arrive as
// deltas; streamVia reassembles them into res.ToolCalls.
func (t *trajTxn) recordStream(req *ChatRequest, res *StreamResult, err error) {
	if t == nil {
		return
	}
	model := ""
	content := ""
	var calls []ToolCall
	tokens := 0
	if req != nil {
		model = req.Model
	}
	if res != nil {
		if res.Model != "" {
			model = res.Model
		}
		calls = res.ToolCalls
		if res.Usage != nil {
			tokens = res.Usage.TotalTokens
		}
	}
	t.finish(req, model, content, calls, tokens, err)
}

func (t *trajTxn) finish(req *ChatRequest, model, content string, calls []ToolCall, tokens int, err error) {
	status := "success"
	if err != nil {
		status = "failed"
	}
	client := ""
	if req != nil {
		client = req.Client
	}

	steps := t.sess.newStepsLocked(t.turn, calls)

	summaries := make([]ToolCallSummary, 0, len(calls))
	for _, c := range calls {
		summaries = append(summaries, ToolCallSummary{
			Name:     c.Function.Name,
			ArgsHash: argsHash(c.Function.Name, c.Function.Arguments),
		})
	}

	rec := TrajectoryRecord{
		TrajectoryID: t.trajectoryID,
		SessionID:    t.sessionID,
		RepoHash:     repoIdentity().hash,
		Client:       client,
		Model:        model,
		Status:       status,
		Turn:         t.turn,
		TotalTokens:  tokens,
		StartedAt:    t.startedAt.UTC().Format(trajTimeLayout),
		EndedAt:      time.Now().UTC().Format(trajTimeLayout),
		Turns: []TurnSummary{{
			Turn:      t.turn,
			Role:      "assistant",
			Content:   truncateRunes(content, maxTurnChars),
			ToolCalls: summaries,
		}},
		Steps:     steps,
		Backfills: t.backfills,
	}
	appendTrajectory(rec)
}

// newStepsLocked builds the pending step events for this turn's tool calls and
// registers them for backfill by the next request. The caller holds sess.mu.
func (s *trajSession) newStepsLocked(turn int, calls []ToolCall) []StepEvent {
	if len(calls) == 0 {
		return nil
	}
	out := make([]StepEvent, 0, len(calls))
	for i, c := range calls {
		se := StepEvent{
			TrajectoryID: s.trajectoryID,
			Turn:         turn,
			Index:        i,
			ToolCallID:   c.ID,
			ToolName:     c.Function.Name,
			Command:      extractCommand(c.Function.Arguments),
			ArgsHash:     argsHash(c.Function.Name, c.Function.Arguments),
			Outcome:      "pending",
		}
		if c.ID != "" {
			s.pending[c.ID] = se
		}
		out = append(out, se)
	}
	return out
}

// backfillLocked matches role=tool messages in the new request back to the
// pending step events of the previous turn, by tool_call_id. It returns the
// updated step events so they can be written on this line.
func (s *trajSession) backfillLocked(msgs []Message) []StepEvent {
	if len(s.pending) == 0 {
		return nil
	}
	var out []StepEvent
	for _, m := range msgs {
		if m.Role != "tool" || m.ToolCallID == "" {
			continue
		}
		se, ok := s.pending[m.ToolCallID]
		if !ok {
			continue
		}
		outcome, code := classifyToolResult(m.Content)
		se.Outcome = outcome
		se.ExitCode = code
		se.StderrSummary = sanitizeStderr(m.Content)
		delete(s.pending, m.ToolCallID)
		out = append(out, se)
	}
	return out
}

// getOrCreateTrajSession returns the session for sid, creating it with a
// content-derived trajectory id on first sight. idle sessions are pruned.
//
// Note: the id mixes time.Now() into the hash, so it is NOT a pure function of
// sid — two gateways serving the same session id mint different trajectory ids.
// That is deliberate (an id identifies this capture, not the client session);
// the session_id field is what joins them, and it is stored alongside.
func getOrCreateTrajSession(sid string) *trajSession {
	if v, ok := trajSessions.Load(sid); ok {
		return v.(*trajSession)
	}
	now := time.Now()
	sum := sha256.Sum256([]byte(sid + "|" + now.UTC().Format(time.RFC3339Nano)))
	sess := &trajSession{
		trajectoryID: "traj-" + hex.EncodeToString(sum[:10]),
		sessionID:    sid,
		startedAt:    now,
		pending:      map[string]StepEvent{},
		lastSeen:     now,
	}
	actual, loaded := trajSessions.LoadOrStore(sid, sess)
	if !loaded {
		pruneTrajSessions(now)
		return sess
	}
	return actual.(*trajSession)
}

// pruneTrajSessions drops sessions idle beyond trajSessionIdle.
func pruneTrajSessions(now time.Time) {
	trajSessions.Range(func(k, v any) bool {
		s := v.(*trajSession)
		s.mu.Lock()
		idle := now.Sub(s.lastSeen) > trajSessionIdle
		s.mu.Unlock()
		if idle {
			trajSessions.Delete(k)
		}
		return true
	})
}

// sessionIDFor derives a session identity: an explicit header first, then a
// feature hash (client + first user message), which stays stable across a
// conversation without depending on the client sending anything.
func sessionIDFor(req *ChatRequest) string {
	for _, h := range []string{"X-Session-Id", "X-Session-ID", "X-Opencode-Session", "X-Claude-Code-Session-Id", "X-Claude-Session-Id"} {
		if v := strings.TrimSpace(req.Headers[h]); v != "" {
			return v
		}
	}
	firstUser := ""
	for _, m := range req.Messages {
		if m.Role == "user" && m.Content != "" {
			firstUser = m.Content
			break
		}
	}
	if firstUser == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(req.Client + "|" + truncateRunes(firstUser, 200)))
	return "fh-" + hex.EncodeToString(sum[:8])
}

// appendTrajectory appends one record as a single JSON line. A write failure is
// logged and swallowed: trajectory is a side path and must never fail a request.
//
// One open/append/close per request keeps the write durable and avoids holding a
// descriptor for a file that retention may rotate. O_APPEND itself is atomic
// per write(2) on a local filesystem, but the lock is still needed on the Go
// side so two goroutines cannot interleave a partial line through a shared
// buffer; do not "optimize" this into a long-lived handle without re-checking
// what happens when the file is replaced underneath it (see the stats ledger's
// rotate path, which had exactly that bug).
func appendTrajectory(rec TrajectoryRecord) {
	data, err := json.Marshal(rec)
	if err != nil {
		return
	}
	trajFileMu.Lock()
	defer trajFileMu.Unlock()
	path := TrajectoryPath()
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			fmt.Fprintf(os.Stderr, "[xylem] trajectory capture skipped, cannot create dir: %v\n", err)
			return
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[xylem] trajectory capture skipped, cannot open file: %v\n", err)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(data, '\n')); err != nil {
		fmt.Fprintf(os.Stderr, "[xylem] trajectory capture skipped, write failed: %v\n", err)
	}
}

// ReadTrajectoryFile parses every non-empty line of the WAL. Broken lines are
// skipped, never fatal: one corrupt append must not blind the projection.
func ReadTrajectoryFile(path string) ([]TrajectoryRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []TrajectoryRecord
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		var rec TrajectoryRecord
		if json.Unmarshal([]byte(line), &rec) != nil || rec.TrajectoryID == "" {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

// legacyTrajTimeLayout is the zone-less local wall-clock shape rows written
// before the trajectory timestamp fix carry. Read-side compatibility only; new
// rows carry trajTimeLayout (RFC3339).
const legacyTrajTimeLayout = "2006-01-02 15:04:05"

// parseWALTime reads a WAL timestamp. New rows are RFC3339 and carry their zone;
// rows written by older builds hold a zone-less wall-clock, read here as UTC —
// the only guess that does not move when the file crosses a container boundary.
// ok=false means the value cannot be dated at all.
func parseWALTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(trajTimeLayout, s); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation(legacyTrajTimeLayout, s, time.UTC); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// trajectoryMaxBytes caps the WAL independently of retention_days: a gateway
// that never restarts (or a machine whose clock went backwards) must not grow
// the file without bound. Beyond this the oldest turns are dropped first.
const trajectoryMaxBytes = 64 << 20 // 64 MiB

// TrajectoryPruneResult reports what one retention pass did to the WAL.
type TrajectoryPruneResult struct {
	Kept    int // lines left in the file
	Dropped int // expired + corrupt + dropped by the size cap
}

// PruneTrajectoryFile applies retention to the WAL and reports what it removed:
//
//   - rows whose timestamp is older than retentionDays are dropped
//     (retentionDays <= 0 means the documented default, 14);
//   - rows that do not parse are dropped — a half line from a crashed append or
//     hand-edited garbage must not survive forever, and must not fail startup;
//   - when the survivors still exceed trajectoryMaxBytes, the oldest go first,
//     so the file keeps the most recent complete records.
//
// The rewrite goes through a temp file plus rename (the WAL is never truncated
// in place, so a crash mid-prune leaves the old file intact) and is skipped
// entirely when there is nothing to drop, which makes repeated startups
// idempotent: a second pass rewrites nothing and does not touch the inode.
func PruneTrajectoryFile(path string, retentionDays int, now time.Time) (TrajectoryPruneResult, error) {
	var res TrajectoryPruneResult
	if retentionDays <= 0 {
		retentionDays = defaultTrajectoryRetentionDays
	}
	cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)

	// Same lock as appendTrajectory: a prune must not interleave with a write,
	// or it could rename a file an appender still holds a descriptor for.
	trajFileMu.Lock()
	defer trajFileMu.Unlock()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return res, nil
		}
		return res, err
	}

	kept := make([]string, 0, 64)
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		var rec TrajectoryRecord
		if json.Unmarshal([]byte(line), &rec) != nil || rec.TrajectoryID == "" {
			res.Dropped++
			continue
		}
		// started_at is the dating field; a row that somehow lacks it can still
		// be placed by its end time before it is declared undatable.
		t, ok := parseWALTime(rec.StartedAt)
		if !ok {
			t, ok = parseWALTime(rec.EndedAt)
		}
		if !ok || t.Before(cutoff) {
			res.Dropped++
			continue
		}
		kept = append(kept, line)
	}

	// Size backstop: drop from the front until the newest lines fit the cap.
	if capped, capDropped := capTrajectoryLines(kept, trajectoryMaxBytes); capDropped > 0 {
		kept = capped
		res.Dropped += capDropped
	}

	res.Kept = len(kept)
	if res.Dropped == 0 {
		return res, nil
	}

	var b strings.Builder
	for _, l := range kept {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if err := fsx.WriteFileAtomic(path, []byte(b.String()), 0o600); err != nil {
		return res, err
	}
	return res, nil
}

// capTrajectoryLines keeps the NEWEST complete lines that fit maxBytes and
// reports how many were dropped from the front. Whole lines only: a byte-count
// truncation would cut a JSON record in half and hand the next read a corrupt
// line.
func capTrajectoryLines(lines []string, maxBytes int) ([]string, int) {
	total := 0
	for _, l := range lines {
		total += len(l) + 1
	}
	if total <= maxBytes {
		return lines, 0
	}
	start := len(lines)
	acc := 0
	for start > 0 {
		n := len(lines[start-1]) + 1
		if acc+n > maxBytes {
			break
		}
		acc += n
		start--
	}
	return lines[start:], start
}

// argsHash is the shared signature: normalized JSON arguments hashed to 16 hex
// characters. It mirrors the loop-breaker's normalization (sorted keys) so the
// same action is "the same" in both features.
func argsHash(name, args string) string {
	h := sha256.New()
	h.Write([]byte(name))
	h.Write([]byte{0})
	h.Write([]byte(normalizeArgsJSON(args)))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// normalizeArgsJSON sorts object keys (encoding/json does this for maps) and
// re-serializes, so {"b":1,"a":2} and {"a":2,"b":1} hash the same. Array order
// is preserved because it can be meaningful.
func normalizeArgsJSON(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return s
	}
	return string(b)
}

// classifyToolResult reads a role=tool message body into (outcome, exit_code).
//
// A bare "error" substring is not a failure: tool output routinely contains
// "no error occurred", "0 errors found" or "error handling complete", and all
// three used to be recorded as failed. The signals are now:
//   - an exit code anywhere in the body (authoritative, wins over the text)
//   - "[tool error]" (the bridge's own marker)
//   - a line that starts with "error:" (anything after it means real trouble)
//   - a line that starts with "panic:" / "fatal:"
//   - the words failed / failing / failure, unless negated ("0 tests failed")
func classifyToolResult(s string) (string, *int) {
	if m := exitCodeRe.FindStringSubmatch(s); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			if n != 0 {
				return "failed", &n
			}
			return "ok", &n
		}
	}
	// Drop the negated success phrasings first so "0 errors found" cannot match
	// the failure words below.
	body := negatedFailureRe.ReplaceAllString(s, " ")
	if strings.Contains(body, "[tool error]") ||
		toolErrorLineRe.MatchString(body) ||
		panicRe.MatchString(body) ||
		failureWordRe.MatchString(body) {
		return "failed", nil
	}
	return "ok", nil
}

// extractCommand pulls a shell command out of a tool call's arguments (Bash
// style tools carry a "command" or "cmd" field), folding the home path.
func extractCommand(args string) string {
	var m map[string]any
	if json.Unmarshal([]byte(args), &m) != nil {
		return ""
	}
	for _, key := range []string{"command", "cmd"} {
		if v, ok := m[key].(string); ok && v != "" {
			return foldHome(v)
		}
	}
	return ""
}

// sanitizeStderr folds the home directory to ~, redacts sk- tokens and keeps
// only the first maxStderrChars characters, so a leaked secret or user name
// never reaches the database.
func sanitizeStderr(s string) string {
	if s == "" {
		return ""
	}
	s = foldHome(s)
	s = secretToken.ReplaceAllString(s, "sk-***")
	return truncateRunes(s, maxStderrChars)
}

// foldHome replaces the user's home directory with ~.
func foldHome(s string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		s = strings.ReplaceAll(s, home, "~")
	}
	return s
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func randomHex() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

// repoInfo is the project fingerprint: git origin plus absolute path. Cached
// for the process — it does not change while the gateway runs.
type repoInfo struct {
	hash   string
	remote string
	dir    string
}

var (
	repoOnce sync.Once
	repoVal  repoInfo
)

func repoIdentity() repoInfo {
	repoOnce.Do(func() {
		dir, _ := os.Getwd()
		remote := ""
		if out, err := exec.Command("git", "config", "--get", "remote.origin.url").Output(); err == nil {
			remote = strings.TrimSpace(string(out))
		}
		sum := sha256.Sum256([]byte(remote + "|" + dir))
		repoVal = repoInfo{hash: hex.EncodeToString(sum[:8]), remote: remote, dir: dir}
	})
	return repoVal
}

// repoAllowed applies trajectory.enable_repos / exclude_repos. An entry may be
// the repo_hash, the remote URL, or the directory base name.
func repoAllowed() bool {
	reg := CurrentRegistry()
	if reg == nil {
		return false
	}
	cfg := reg.TrajectoryConfig()
	id := repoIdentity()
	base := filepath.Base(id.dir)
	match := func(list []string) bool {
		for _, e := range list {
			e = strings.TrimSpace(e)
			if e == "" {
				continue
			}
			if e == id.hash || strings.EqualFold(e, id.remote) || e == base {
				return true
			}
		}
		return false
	}
	if len(cfg.EnableRepos) > 0 && !match(cfg.EnableRepos) {
		return false
	}
	if len(cfg.ExcludeRepos) > 0 && match(cfg.ExcludeRepos) {
		return false
	}
	return true
}
