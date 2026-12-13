package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/store"
)

// countingTrajectorySink counts projections; it stands in for the SurrealDB sink
// so the pump-lifetime test needs no database.
type countingTrajectorySink struct{ n atomic.Int32 }

func (c *countingTrajectorySink) UpsertTrajectory(context.Context, []core.TrajectoryRecord) error {
	c.n.Add(1)
	return nil
}

func (c *countingTrajectorySink) QuerySolvedBy(context.Context, string) ([]store.SolvedByRow, error) {
	return nil, nil
}

// The remaining methods make it a store.Sink too, so trajectoryPump (which takes
// a Sink and type-asserts TrajectorySink) can be exercised directly.
func (c *countingTrajectorySink) Ping(context.Context) error { return nil }

func (c *countingTrajectorySink) UpsertBatch(context.Context, []core.RequestLog) error { return nil }

func (c *countingTrajectorySink) Close(context.Context) error { return nil }

// TestStartTrajectoryPumpStops proves serveApp can shut the projection goroutine
// down: stop() returns only after the pump has actually exited, and nothing is
// projected afterwards. Starting the pump with context.Background() (the old
// code) left it running after the HTTP server stopped.
func TestStartTrajectoryPumpStops(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trajectory.jsonl")
	if err := os.WriteFile(path, []byte(`{"trajectory_id":"t1","turn":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sink := &countingTrajectorySink{}
	stop := startTrajectoryPump(sink, path, 5*time.Millisecond)

	// Wait for at least one tick so the assertion is "it stopped", not "it never
	// started".
	deadline := time.Now().Add(2 * time.Second)
	for sink.n.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if sink.n.Load() == 0 {
		t.Fatal("pump never projected; test setup is wrong")
	}

	stopped := make(chan struct{})
	go func() {
		stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stop() did not return within 2s: pump outlived the server")
	}

	after := sink.n.Load()
	time.Sleep(30 * time.Millisecond)
	if got := sink.n.Load(); got != after {
		t.Fatalf("pump kept projecting after stop: %d -> %d", after, got)
	}

	// stop is idempotent (serveApp defers it; nothing must panic on a second call).
	stop()
}

// TestTrajectoryPumpNoSinkIsNoop proves the pump is simply not started when the
// database sink is absent or does not implement TrajectorySink.
func TestTrajectoryPumpNoSinkIsNoop(t *testing.T) {
	if stop := trajectoryPump(nil); stop == nil {
		t.Fatal("trajectoryPump(nil) must return a no-op stop func, not nil")
	} else {
		stop()
	}
	// Capture is ON by default since 2.9.0, so "off" has to be asked for
	// explicitly — and that explicit off is what this test pins.
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"providers":[],"trajectory":{"enable":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := core.LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	core.InitRegistry(reg)
	if core.TrajectoryEnabled() {
		t.Fatal("explicit trajectory.enable=false must switch capture off")
	}
	sink := &countingTrajectorySink{}
	stop := trajectoryPump(sink)
	time.Sleep(20 * time.Millisecond)
	stop()
	if sink.n.Load() != 0 {
		t.Fatalf("disabled trajectory must not project, got %d calls", sink.n.Load())
	}
}

// TestPruneTrajectoryAppliesRetention proves serveApp's startup hook really
// reaches the WAL: retention_days used to be declared but never read, so
// ~/.xylem/trajectory.jsonl was never trimmed.
func TestPruneTrajectoryAppliesRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"providers":[],"trajectory":{"retention_days":14}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := core.LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	core.InitRegistry(reg)

	old := time.Now().Add(-40 * 24 * time.Hour).UTC().Format(time.RFC3339)
	fresh := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	wal := filepath.Join(t.TempDir(), "trajectory.jsonl")
	body := `{"trajectory_id":"old","started_at":"` + old + `"}` + "\n" +
		`{"trajectory_id":"fresh","started_at":"` + fresh + `"}` + "\n"
	if err := os.WriteFile(wal, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XYLEM_TRAJECTORY", wal)

	pruneTrajectory()
	recs, err := core.ReadTrajectoryFile(wal)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].TrajectoryID != "fresh" {
		t.Fatalf("retention kept %d records (%v), want only the fresh one", len(recs), recs)
	}

	// A second startup pass must not touch the file any further.
	pruneTrajectory()
	recs, err = core.ReadTrajectoryFile(wal)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].TrajectoryID != "fresh" {
		t.Fatalf("retention is not idempotent: %v", recs)
	}
}

// TestTrajectoryPumpRunsByDefault is the other half of the flip: with no
// trajectory section at all the pump must start and project the WAL.
func TestTrajectoryPumpRunsByDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"providers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := core.LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	core.InitRegistry(reg)
	if !core.TrajectoryEnabled() {
		t.Fatal("trajectory must be on when the section is absent")
	}

	wal := filepath.Join(t.TempDir(), "trajectory.jsonl")
	line := `{"trajectory_id":"t-default","session_id":"s","status":"success","started_at":"2026-12-13T10:00:00Z"}` + "\n"
	if err := os.WriteFile(wal, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XYLEM_TRAJECTORY", wal)

	sink := &countingTrajectorySink{}
	stop := startTrajectoryPump(sink, wal, time.Second)
	defer stop()
	deadline := time.Now().Add(3 * time.Second)
	for sink.n.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if sink.n.Load() == 0 {
		t.Fatal("default-on trajectory never projected the WAL")
	}
}
