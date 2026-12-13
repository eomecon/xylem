package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/eomecon/xylem/internal/core"
)

// fakeTrajectorySink captures the records passed to it, for the projection
// plumbing test that must not depend on a live database. The mutex is there
// because the pump goroutine calls it while the test reads the counters.
type fakeTrajectorySink struct {
	mu      sync.Mutex
	records []core.TrajectoryRecord
	calls   int
}

func (f *fakeTrajectorySink) UpsertTrajectory(_ context.Context, recs []core.TrajectoryRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.records = append(f.records, recs...)
	return nil
}

func (f *fakeTrajectorySink) callsCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeTrajectorySink) QuerySolvedBy(context.Context, string) ([]SolvedByRow, error) {
	return nil, nil
}

// TestMergeTrajectoryRecords proves the WAL lines fold into one trajectory
// document: turns are deduped by number, tokens summed, steps kept in their
// post-backfill state.
func TestMergeTrajectoryRecords(t *testing.T) {
	exit := 1
	recs := []core.TrajectoryRecord{
		{
			TrajectoryID: "traj-a", SessionID: "s", RepoHash: "r", Client: "Claude Code",
			Model: "m1", Status: "success", Turn: 1, TotalTokens: 10,
			StartedAt: "2026-12-13 10:00:00", EndedAt: "2026-12-13 10:00:01",
			Turns: []core.TurnSummary{{Turn: 1, Role: "assistant", Content: "run tests"}},
			Steps: []core.StepEvent{{TrajectoryID: "traj-a", Turn: 1, Index: 0, ToolName: "Bash", ArgsHash: "h1", Outcome: "pending"}},
		},
		{
			TrajectoryID: "traj-a", SessionID: "s", RepoHash: "r", Client: "Claude Code",
			Model: "m2", Status: "success", Turn: 2, TotalTokens: 7,
			StartedAt: "2026-12-13 10:00:05", EndedAt: "2026-12-13 10:00:06",
			Turns:     []core.TurnSummary{{Turn: 2, Role: "assistant", Content: "fix"}},
			Backfills: []core.StepEvent{{TrajectoryID: "traj-a", Turn: 1, Index: 0, ToolName: "Bash", ArgsHash: "h1", Outcome: "failed", ExitCode: &exit}},
		},
	}
	merged := mergeTrajectoryRecords(recs)
	if len(merged) != 1 {
		t.Fatalf("want 1 merged trajectory, got %d", len(merged))
	}
	m := merged[0]
	if m.totalTokens != 17 {
		t.Fatalf("total_tokens = %d, want 17", m.totalTokens)
	}
	if m.model != "m2" {
		t.Fatalf("latest model should win: %q", m.model)
	}
	if got := len(m.sortedTurns()); got != 2 {
		t.Fatalf("want 2 turns, got %d", got)
	}
	steps := m.sortedSteps()
	if len(steps) != 1 {
		t.Fatalf("want 1 step, got %d", len(steps))
	}
	if steps[0].Outcome != "failed" || steps[0].ExitCode == nil || *steps[0].ExitCode != 1 {
		t.Fatalf("step should be backfilled to failed/1: %+v", steps[0])
	}
}

// TestProjectTrajectoryFile proves the pump reads a WAL file and hands every
// record to the sink, and reports the distinct trajectory count.
func TestProjectTrajectoryFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trajectory.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range []core.TrajectoryRecord{
		{TrajectoryID: "t1", Turn: 1},
		{TrajectoryID: "t1", Turn: 2},
		{TrajectoryID: "t2", Turn: 1},
	} {
		b, _ := json.Marshal(rec)
		f.Write(append(b, '\n'))
	}
	f.Close()

	sink := &fakeTrajectorySink{}
	n, err := ProjectTrajectoryFile(context.Background(), sink, path)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if n != 2 {
		t.Fatalf("distinct trajectories = %d, want 2", n)
	}
	if len(sink.records) != 3 {
		t.Fatalf("sink should receive all 3 lines, got %d", len(sink.records))
	}
}

// TestProjectTrajectoryFileMissing is a no-op when there is no WAL yet.
func TestProjectTrajectoryFileMissing(t *testing.T) {
	sink := &fakeTrajectorySink{}
	n, err := ProjectTrajectoryFile(context.Background(), sink, filepath.Join(t.TempDir(), "nope.jsonl"))
	if err != nil {
		t.Fatalf("missing file must not error: %v", err)
	}
	if n != 0 || sink.calls != 0 {
		t.Fatalf("missing file should project nothing: n=%d calls=%d", n, sink.calls)
	}
}

// TestTrajectoryRecordIDsDeterministic proves the record ids are content
// derived, so a replay writes the same rows.
func TestTrajectoryRecordIDsDeterministic(t *testing.T) {
	a := trajectoryIDString("traj-x")
	if a != trajectoryIDString("traj-x") {
		t.Fatal("trajectory id must be deterministic")
	}
	if a == trajectoryIDString("traj-y") {
		t.Fatal("different trajectories must differ")
	}
	if stepEventIDString("traj-x", 1, 0) != stepEventIDString("traj-x", 1, 0) {
		t.Fatal("step id must be deterministic")
	}
	if stepEventIDString("traj-x", 1, 0) == stepEventIDString("traj-x", 1, 1) {
		t.Fatal("different step indexes must differ")
	}
}

// TestRunTrajectoryPumpStopsOnCancel proves the pump goroutine exits when its
// context is cancelled. Without this the projection pump survives the HTTP
// server (context.Background() never cancels) and the process keeps a leaked
// goroutine and DB connection per start.
func TestRunTrajectoryPumpStopsOnCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trajectory.jsonl")
	if err := os.WriteFile(path, []byte(`{"trajectory_id":"t1","turn":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sink := &fakeTrajectorySink{}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunTrajectoryPump(ctx, sink, path, 5*time.Millisecond, nil)
	}()

	// Wait until the pump has ticked at least once, so the assertion below is
	// "it stopped", not "it never started".
	deadline := time.Now().Add(2 * time.Second)
	for sink.callsCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if sink.callsCount() == 0 {
		t.Fatal("pump never projected anything; test setup is wrong")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pump did not exit within 2s of cancel: goroutine leak")
	}

	// No further projections after the pump returned.
	after := sink.callsCount()
	time.Sleep(30 * time.Millisecond)
	if got := sink.callsCount(); got != after {
		t.Fatalf("pump kept projecting after cancel: calls %d -> %d", after, got)
	}
}

// TestParseTrajTimeAcceptsLegacyLayout proves old WAL rows (zone-less local
// wall clock) still parse — as UTC, which is the only reading that does not
// shift when the file is read from another container or across a DST boundary.
func TestParseTrajTimeAcceptsLegacyLayout(t *testing.T) {
	cases := []struct {
		in   string
		want time.Time
	}{
		{"2026-12-13 10:00:00", time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)},
		{"2026-12-13T10:00:00Z", time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)},
		{"2026-12-13T18:00:00+08:00", time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		got := parseTrajTime(c.in)
		if !got.Equal(c.want) {
			t.Errorf("parseTrajTime(%q) = %s, want %s", c.in, got, c.want)
		}
	}
	if !parseTrajTime("").IsZero() {
		t.Error("empty timestamp must be zero")
	}
	if !parseTrajTime("not a time").IsZero() {
		t.Error("garbage timestamp must be zero, not a shifted local time")
	}
}

// TestTrajectoryProjectionLive runs a real projection + solved_by query against
// a SurrealDB named by XYLEM_SURREAL_TEST_ENDPOINT (with XYLEM_SURREAL_USER /
// XYLEM_SURREAL_PASS). It skips when the endpoint is not set, so CI stays
// hermetic; the acceptance run sets it to prove the projection for real.
func TestTrajectoryProjectionLive(t *testing.T) {
	endpoint := os.Getenv("XYLEM_SURREAL_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("set XYLEM_SURREAL_TEST_ENDPOINT to run the live projection test")
	}
	ctx := context.Background()
	cfg := Config{
		Enable:    true,
		Endpoint:  endpoint,
		Namespace: "xylem_traj_test",
		Database:  "p0_" + key16(time.Now().String()),
	}
	sink, err := Open(ctx, cfg, t.Logf)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if sink == nil {
		t.Skip("surrealdb unreachable")
	}
	ts, ok := sink.(TrajectorySink)
	if !ok {
		t.Fatal("sink does not implement TrajectorySink")
	}
	defer sink.Close(ctx)

	// Two trajectories in the same repo, same command: traj-fail runs the
	// command and gets exit 1; traj-fix later runs the same command and
	// succeeds. The strong rule must produce one solved_by edge.
	exit1 := 1
	exit0 := 0
	records := []core.TrajectoryRecord{
		{
			TrajectoryID: "traj-fail", SessionID: "s1", RepoHash: "repo1", Client: "Claude Code",
			Model: "m-fail", Status: "failed", Turn: 1, TotalTokens: 5,
			StartedAt: "2026-12-13 10:00:00", EndedAt: "2026-12-13 10:00:01",
			Turns: []core.TurnSummary{{Turn: 1, Role: "assistant", Content: "go test"}},
			Steps: []core.StepEvent{{Turn: 1, Index: 0, ToolName: "Bash", Command: "go test ./...", ArgsHash: "samehash", Outcome: "failed", ExitCode: &exit1}},
		},
		{
			TrajectoryID: "traj-fix", SessionID: "s1", RepoHash: "repo1", Client: "Claude Code",
			Model: "m-fix", Status: "success", Turn: 1, TotalTokens: 6,
			StartedAt: "2026-12-13 10:01:00", EndedAt: "2026-12-13 10:01:01",
			Turns: []core.TurnSummary{{Turn: 1, Role: "assistant", Content: "fixed"}},
			Steps: []core.StepEvent{{Turn: 1, Index: 0, ToolName: "Bash", Command: "go test ./...", ArgsHash: "samehash", Outcome: "ok", ExitCode: &exit0}},
		},
	}
	if err := ts.UpsertTrajectory(ctx, records); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// Replay must be idempotent: no duplicate rows or edges.
	if err := ts.UpsertTrajectory(ctx, records); err != nil {
		t.Fatalf("replay upsert: %v", err)
	}

	rows, err := ts.QuerySolvedBy(ctx, "go test")
	if err != nil {
		t.Fatalf("query solved_by: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("want exactly 1 solved_by edge (replay idempotent), got %d: %+v", len(rows), rows)
	}
	if !rows[0].Verified || rows[0].Confidence != 1.0 {
		t.Fatalf("strong rule should be verified/1.0: %+v", rows[0])
	}
	if rows[0].FixModel != "m-fix" {
		t.Fatalf("edge should point at the fixing trajectory: %+v", rows[0])
	}
	if rows[0].Command != "go test ./..." {
		t.Fatalf("row should carry the failed command: %+v", rows[0])
	}

	// The command filter is pushed into SurrealQL, so this proves the server-side
	// filter actually narrows the result set (and that it is case-insensitive).
	upper, err := ts.QuerySolvedBy(ctx, "GO TEST")
	if err != nil {
		t.Fatalf("query solved_by (uppercase): %v", err)
	}
	if len(upper) != 1 {
		t.Fatalf("case-insensitive filter should still match: %+v", upper)
	}
	none, err := ts.QuerySolvedBy(ctx, "npm install")
	if err != nil {
		t.Fatalf("query solved_by (non-matching): %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("non-matching command must filter everything out, got %+v", none)
	}
	all, err := ts.QuerySolvedBy(ctx, "")
	if err != nil {
		t.Fatalf("query solved_by (all): %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("empty filter must return every edge, got %+v", all)
	}
}
