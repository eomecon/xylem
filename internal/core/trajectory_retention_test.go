package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// walLine renders one WAL record with the given start time.
func walLine(t *testing.T, id string, started time.Time) string {
	t.Helper()
	rec := TrajectoryRecord{
		TrajectoryID: id,
		SessionID:    "s",
		Status:       "success",
		Turn:         1,
		StartedAt:    started.UTC().Format(trajTimeLayout),
		EndedAt:      started.UTC().Format(trajTimeLayout),
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func trajIDs(t *testing.T, path string) []string {
	t.Helper()
	recs, err := ReadTrajectoryFile(path)
	if err != nil {
		t.Fatalf("read WAL: %v", err)
	}
	out := make([]string, 0, len(recs))
	for _, r := range recs {
		out = append(out, r.TrajectoryID)
	}
	return out
}

// TestPruneTrajectoryDropsExpiredKeepsRecent is the core contract: retention_days
// was declared but never read, so the WAL grew forever. Rows past the window go,
// rows inside it stay.
func TestPruneTrajectoryDropsExpiredKeepsRecent(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "trajectory.jsonl")
	body := strings.Join([]string{
		walLine(t, "old", now.Add(-30*24*time.Hour)),
		walLine(t, "fresh", now.Add(-24*time.Hour)),
		walLine(t, "edge", now.Add(-13*24*time.Hour)),
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := PruneTrajectoryFile(path, 14, now)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if res.Dropped != 1 || res.Kept != 2 {
		t.Fatalf("prune result = %+v, want dropped=1 kept=2", res)
	}
	ids := trajIDs(t, path)
	if len(ids) != 2 || ids[0] != "fresh" || ids[1] != "edge" {
		t.Fatalf("surviving rows = %v, want [fresh edge]", ids)
	}
}

// TestPruneTrajectoryDropsCorruptLines proves a half-written append (a crash
// mid-line) and hand-edited garbage do not survive, and do not make the prune
// fail: retention must never keep the gateway from starting.
func TestPruneTrajectoryDropsCorruptLines(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "trajectory.jsonl")
	body := strings.Join([]string{
		`{"trajectory_id":"half","started_at":"2026-12-1`, // truncated by a crash
		`not json at all`,
		`{"trajectory_id":"","started_at":"2026-12-13T11:00:00Z"}`, // datable but no id
		`{"trajectory_id":"untimed","started_at":"yesterday"}`,
		walLine(t, "good", now.Add(-time.Hour)),
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := PruneTrajectoryFile(path, 14, now)
	if err != nil {
		t.Fatalf("prune must not fail on corrupt rows: %v", err)
	}
	if res.Dropped != 4 || res.Kept != 1 {
		t.Fatalf("prune result = %+v, want dropped=4 kept=1", res)
	}
	ids := trajIDs(t, path)
	if len(ids) != 1 || ids[0] != "good" {
		t.Fatalf("surviving rows = %v, want [good]", ids)
	}
}

// TestPruneTrajectoryIdempotent proves a second pass rewrites nothing: after the
// first prune the file already satisfies retention, so its content, mode and
// inode must all be untouched (a rewrite per startup would be a needless risk to
// the WAL).
func TestPruneTrajectoryIdempotent(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "trajectory.jsonl")
	body := walLine(t, "old", now.Add(-40*24*time.Hour)) + "\n" +
		walLine(t, "fresh", now.Add(-time.Hour)) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := PruneTrajectoryFile(path, 14, now); err != nil {
		t.Fatalf("first prune: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeStat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	res, err := PruneTrajectoryFile(path, 14, now)
	if err != nil {
		t.Fatalf("second prune: %v", err)
	}
	if res.Dropped != 0 || res.Kept != 1 {
		t.Fatalf("second prune result = %+v, want dropped=0 kept=1", res)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	afterStat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("second prune changed the file:\nbefore=%q\nafter=%q", before, after)
	}
	if !os.SameFile(beforeStat, afterStat) {
		t.Fatal("second prune replaced the file even though nothing had to be dropped")
	}
}

// TestPruneTrajectoryDefaultRetentionWhenUnset covers retention_days <= 0: it
// means "not configured", which is the documented 14 days — not "keep forever".
func TestPruneTrajectoryDefaultRetentionWhenUnset(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	for _, days := range []int{0, -1} {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("trajectory-%d.jsonl", days))
		body := walLine(t, "too-old", now.Add(-20*24*time.Hour)) + "\n" +
			walLine(t, "recent", now.Add(-24*time.Hour)) + "\n"
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := PruneTrajectoryFile(path, days, now)
		if err != nil {
			t.Fatalf("retention_days=%d: %v", days, err)
		}
		if res.Dropped != 1 || res.Kept != 1 {
			t.Fatalf("retention_days=%d result = %+v, want the 14-day default applied", days, res)
		}
	}
}

// TestPruneTrajectoryMissingFileIsNoop: a fresh install has no WAL yet.
func TestPruneTrajectoryMissingFileIsNoop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trajectory.jsonl")
	res, err := PruneTrajectoryFile(path, 14, time.Now())
	if err != nil {
		t.Fatalf("missing WAL must be a no-op, got %v", err)
	}
	if res.Dropped != 0 || res.Kept != 0 {
		t.Fatalf("result = %+v, want empty", res)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("prune must not create the WAL, stat err = %v", err)
	}
}

// TestCapTrajectoryLinesKeepsNewestWholeLines covers the size backstop: past the
// cap the OLDEST records go first, and only whole lines survive so the next read
// never meets a half record.
func TestCapTrajectoryLinesKeepsNewestWholeLines(t *testing.T) {
	lines := []string{"aaaa", "bbbb", "cccc", "dddd"}
	kept, dropped := capTrajectoryLines(lines, 10) // 2 lines fit (5 bytes each)
	if dropped != 2 {
		t.Fatalf("dropped = %d, want 2", dropped)
	}
	if strings.Join(kept, ",") != "cccc,dddd" {
		t.Fatalf("kept = %v, want the newest two", kept)
	}
	if kept2, dropped2 := capTrajectoryLines(lines, 1000); dropped2 != 0 || len(kept2) != 4 {
		t.Fatalf("under the cap nothing may be dropped: kept=%v dropped=%d", kept2, dropped2)
	}
}
