package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/store"
)

// warnf is the gateway's startup/runtime warning sink: warnings go to stderr
// and never abort the process.
func warnf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[xylem] "+format+"\n", args...)
}

// serveApp mounts the generated route table (app/routes_gen.go) and listens.
//
// Routes live in routes/routes.json and are turned into mount(mux) by
// `make gen`; this file only owns the server lifecycle.
func serveApp(addr string) error {
	// The loop breaker keeps a process-lifetime cleanup goroutine; stop it on
	// the one orderly exit this server has (ListenAndServe returning).
	defer core.StopBreaker()
	sink, err := attachRemoteConfig()
	if err != nil {
		return err
	}
	// Retention runs after the config is settled (it may have been adopted from
	// the database) and before the pump starts reading the WAL: the file is the
	// source of truth for the projection and nothing else trims it, so a gateway
	// that never restarts would otherwise grow it forever (trajectory.retention_days).
	pruneTrajectory()
	// The trajectory pump is a background goroutine tied to this server, not to
	// the process: starting it with context.Background() would keep it running
	// after ListenAndServe returns (a leaked goroutine holding a DB connection).
	stopPump := trajectoryPump(sink)
	defer stopPump()

	mux := http.NewServeMux()
	mount(mux)
	return http.ListenAndServe(addr, mux)
}

// authTokenStore is the durable side of device tokens (implemented by the
// surrealdb sink). Kept as a local interface so the gateway still starts when
// the database is absent.
type authTokenStore interface {
	LoadAuthTokens(ctx context.Context) ([]core.AuthToken, error)
	SaveAuthToken(ctx context.Context, tok core.AuthToken) error
	DeleteAuthToken(ctx context.Context, id string) error
}

// pruneTrajectory applies trajectory.retention_days to the WAL once at startup.
// Nothing else trims that file, so retention_days used to be a declared-but-dead
// field. A failed prune is a warning: retention is housekeeping and must never
// keep the gateway from starting. When capture is off the file is left alone —
// it belongs to the operator then.
func pruneTrajectory() {
	cfg := core.CurrentTrajectoryConfig()
	if !cfg.IsEnabled() {
		return
	}
	res, err := core.PruneTrajectoryFile(core.TrajectoryPath(), cfg.RetentionDaysOrDefault(), time.Now())
	if err != nil {
		warnf("trajectory retention skipped: %v", err)
		return
	}
	if res.Dropped > 0 {
		warnf("trajectory retention dropped %d expired or unreadable records, kept %d", res.Dropped, res.Kept)
	}
}

// trajectoryPump starts the WAL -> SurrealDB projection when trajectory capture
// is on and the sink can project it. The returned stop function cancels the
// pump and waits for it to return, so serveApp never leaves it behind.
func trajectoryPump(sink store.Sink) func() {
	if sink == nil || !core.TrajectoryEnabled() {
		return func() {}
	}
	ts, ok := sink.(store.TrajectorySink)
	if !ok {
		return func() {}
	}
	return startTrajectoryPump(ts, core.TrajectoryPath(), time.Second)
}

// startTrajectoryPump runs the pump under a cancellable context and returns the
// stop function (cancel + wait). Split out from trajectoryPump so a test can
// prove the goroutine really exits when the server stops.
func startTrajectoryPump(ts store.TrajectorySink, path string, interval time.Duration) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		store.RunTrajectoryPump(ctx, ts, path, interval, warnf)
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

// attachRemoteConfig wires the database-backed config store, if one is
// configured and reachable. It returns the sink so the caller owns the lifetime
// of anything started from it (the trajectory pump).
//
// Boot order matters: the file config has to be read first, because it holds
// the storage.surrealdb section that tells us where the database is. Only then
// can the database answer "do you have a newer config than this file?".
//
// Failure modes:
//   - storage.surrealdb.enable is false: nothing happens, file-only as before
//   - database unreachable: a warning, then file-only (the gateway starts)
//   - authentication failure while the database is on by DEFAULT (no explicit
//     enable in the file): a warning, then file-only — the feature ships on, so
//     a credential mismatch must not keep a machine that never asked for
//     SurrealDB from starting
//   - authentication failure with an explicit "enable": true: fatal — the
//     operator asked for the database, so a wrong credential never fixes itself
//     and silently running file-only would hide the mistake
func attachRemoteConfig() (store.Sink, error) {
	reg := core.CurrentRegistry()
	cfg := store.ConfigFromCore(reg.StorageConfig().SurrealDB)
	if !cfg.Enable {
		return nil, nil
	}

	ctx := context.Background()

	sink, err := store.Open(ctx, cfg, warnf)
	if err != nil {
		return nil, err
	}
	if sink == nil {
		return nil, nil // degraded: file ledger and file config only
	}

	// The sink carries the config store methods; a Sink without them means a
	// database-backed config is not supported by this build of the store.
	cs, ok := sink.(core.ConfigStore)
	if !ok {
		warnf("surrealdb sink does not implement config storage, keeping the local file")
		return sink, nil
	}

	// Device tokens live in the same database: a restart must not log every
	// device out, and the console needs a durable list to revoke from.
	if ts, ok := sink.(authTokenStore); ok {
		if err := core.DefaultAuth().AttachPersistence(
			func() ([]core.AuthToken, error) { return ts.LoadAuthTokens(ctx) },
			func(t core.AuthToken) error { return ts.SaveAuthToken(ctx, t) },
			func(id string) error { return ts.DeleteAuthToken(ctx, id) },
		); err != nil {
			warnf("device tokens will not survive a restart: %v", err)
		}
	}

	// The toolkit is content, not config: keep it in the database so a redeploy
	// or a wiped checkout does not lose the skills, and serve bodies on demand.
	if ks, ok := sink.(core.ToolkitStore); ok {
		core.AttachToolkitStore(ks)
	}

	// Knowledge queries read the step_event / solved_by projection. Without a
	// database the core falls back to scanning the trajectory WAL, which is the
	// source of truth anyway, so this attachment is an optimisation, not a
	// requirement.
	if ks, ok := sink.(core.KnowledgeSource); ok {
		core.AttachKnowledgeSource(ks)
	}

	adopted, err := reg.AttachRemoteConfig(ctx, cs)
	if err != nil {
		warnf("remote config unavailable, continuing with the local file: %v", err)
		return sink, nil
	}
	if adopted {
		warnf("config loaded from surrealdb")
	} else {
		warnf("config seeded into surrealdb from %s", core.DefaultRegistryPath())
	}
	return sink, nil
}
