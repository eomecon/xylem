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
	// trajectory.enable is off in a default test registry, so even a real sink
	// yields a no-op.
	if core.TrajectoryEnabled() {
		t.Skip("trajectory capture is enabled in this environment")
	}
	sink := &countingTrajectorySink{}
	stop := trajectoryPump(sink)
	time.Sleep(20 * time.Millisecond)
	stop()
	if sink.n.Load() != 0 {
		t.Fatalf("disabled trajectory must not project, got %d calls", sink.n.Load())
	}
}
