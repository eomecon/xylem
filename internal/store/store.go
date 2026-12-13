// Package store projects the gateway's runtime state (request ledger, model
// cooldowns) from the local JSON files into SurrealDB for querying.
//
// The files stay the only source of truth. SurrealDB is a queryable projection
// of them, not a replacement: when the database is unreachable the pump stalls
// and retries while the ledger keeps appending exactly as before. There is no
// "switch over" moment, so there is no window where records are lost.
package store

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/eomecon/xylem/internal/core"
)

// Sink is the projection target. The file ledger is not a Sink — it is the
// source of truth and lives outside this abstraction.
type Sink interface {
	// Ping probes the database; the pump uses it to decide whether to retry.
	Ping(ctx context.Context) error
	// UpsertBatch idempotently writes a batch of ledger records. The same
	// record written twice must not produce a duplicate row.
	UpsertBatch(ctx context.Context, logs []core.RequestLog) error
	// Close flushes and releases the connection.
	Close(ctx context.Context) error
}

// Querier is implemented by Sinks that can answer structured history queries.
// It is a separate interface so a Sink does not have to fake support: the
// caller type-asserts instead of every Sink stubbing it out.
type Querier interface {
	Query(ctx context.Context, q HistoryQuery) ([]HistoryRow, error)
}

// Config configures the SurrealDB projection. It mirrors the storage.surrealdb
// section of the gateway's config file; credentials never live here.
//
// Enable/EnableExplicit are the resolved pair, not the raw file: IsEnabled on
// the config section folds "not written" into on, and EnableExplicit records
// whether the operator actually wrote enable. That distinction decides what an
// authentication failure means at startup (see Open).
type Config struct {
	Enable bool `json:"enable"`
	// EnableExplicit is true only when the config file carried an explicit
	// storage.surrealdb.enable. Default-on (false here) degrades instead of
	// failing on a bad credential; explicit-on stays fatal.
	EnableExplicit  bool   `json:"-"`
	Endpoint        string `json:"endpoint"`
	Namespace       string `json:"namespace"`
	Database        string `json:"database"`
	AllowRawSQL     bool   `json:"allow_raw_sql"`
	BatchSize       int    `json:"batch_size"`
	FlushIntervalMs int    `json:"flush_interval_ms"`
	RetentionDays   int    `json:"retention_days"`
	SweepIntervalMs int    `json:"sweep_interval_ms"`
}

// DefaultConfig is the documented default. Enable is true since 2.9.0: the
// projection is a selling point of the gateway, and a machine without a database
// degrades to the file ledger with one warning. EnableExplicit stays false —
// "on by default" is not the same claim as "the operator asked for it".
func DefaultConfig() Config {
	return Config{
		Enable:          true,
		Endpoint:        "ws://127.0.0.1:20202",
		Namespace:       "xylem",
		Database:        "gateway",
		AllowRawSQL:     false,
		BatchSize:       200,
		FlushIntervalMs: 1000,
		RetentionDays:   14,
		SweepIntervalMs: 3600000,
	}
}

// Normalize fills zero fields with their defaults.
func (c Config) Normalize() Config {
	d := DefaultConfig()
	if c.Endpoint == "" {
		c.Endpoint = d.Endpoint
	}
	if c.Namespace == "" {
		c.Namespace = d.Namespace
	}
	if c.Database == "" {
		c.Database = d.Database
	}
	if c.BatchSize <= 0 {
		c.BatchSize = d.BatchSize
	}
	if c.FlushIntervalMs <= 0 {
		c.FlushIntervalMs = d.FlushIntervalMs
	}
	if c.RetentionDays <= 0 {
		c.RetentionDays = d.RetentionDays
	}
	if c.SweepIntervalMs <= 0 {
		c.SweepIntervalMs = d.SweepIntervalMs
	}
	return c
}

// ConfigFromCore converts the persisted config shape into the store's runtime
// config. The two types are separate on purpose: core owns the on-disk shape
// (no SDK dependency), store owns runtime semantics (defaults, env overrides).
func ConfigFromCore(c core.SurrealDBConfig) Config {
	return Config{
		Enable:          c.IsEnabled(),
		EnableExplicit:  c.Enable != nil,
		Endpoint:        c.Endpoint,
		Namespace:       c.Namespace,
		Database:        c.Database,
		AllowRawSQL:     c.AllowRawSQL,
		BatchSize:       c.BatchSize,
		FlushIntervalMs: c.FlushIntervalMs,
		RetentionDays:   c.RetentionDays,
		SweepIntervalMs: c.SweepIntervalMs,
	}
}

// ApplyEnv overrides non-sensitive fields from environment variables.
// Credentials are read separately — they never come from the config file,
// because that file gets backed up, returned by GET /api/config and pasted
// into issues.
func (c Config) ApplyEnv() Config {
	if v := os.Getenv("XYLEM_SURREAL_ENDPOINT"); v != "" {
		c.Endpoint = v
	}
	return c
}

// credentials resolves the auth pair. Anonymous is a legitimate answer:
// SurrealDB is often started unauthenticated for local development, and an
// empty credential must not be treated as a configuration error.
type credentials struct {
	user      string
	pass      string
	anonymous bool
}

func resolveCredentials() credentials {
	u := os.Getenv("XYLEM_SURREAL_USER")
	p := os.Getenv("XYLEM_SURREAL_PASS")
	return credentials{user: u, pass: p, anonymous: u == "" && p == ""}
}

// Open connects to SurrealDB according to cfg and returns the Sink.
//
// It returns (nil, nil) in three cases, all of which mean "no sink, keep going":
//   - cfg.Enable is false (storage.surrealdb.enable written as false): off.
//   - The database is unreachable: degraded mode. The caller logs warnf once
//     and runs the file ledger alone until a later Open succeeds.
//   - Authentication failed while the database was only on by DEFAULT (the
//     operator never wrote enable). The feature is on out of the box, so a mere
//     credential mismatch must not keep a gateway down on a machine that never
//     asked for SurrealDB.
//
// It returns a non-nil error only for configuration mistakes that will never
// fix themselves: an authentication failure when the operator explicitly wrote
// storage.surrealdb.enable: true. There the typo is theirs and silently
// degrading would hide it.
func Open(ctx context.Context, cfg Config, warnf func(format string, args ...any)) (Sink, error) {
	cfg = cfg.Normalize().ApplyEnv()
	if !cfg.Enable {
		return nil, nil
	}
	creds := resolveCredentials()
	if creds.anonymous && !isLoopback(cfg.Endpoint) {
		warnf("surrealdb endpoint %q is not loopback and no credentials are set; connecting anyway", cfg.Endpoint)
	}

	// A bounded connect context keeps a dead endpoint from stalling startup.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	db, err := connect(ctx, cfg, creds, warnf)
	if err != nil {
		return nil, openFailure(cfg, err, warnf)
	}
	return db, nil
}

// openFailure turns a failed connect into Open's answer: a fatal error, or a
// warning plus degrade to the file ledger.
//
// The authentication case is the one that depends on WHO asked for the database.
// With an explicit storage.surrealdb.enable: true the operator wants it, so a
// wrong credential is a configuration error and stays fatal. With the default-on
// case they never wrote anything, so a credential mismatch on a machine that was
// not trying to use SurrealDB must not keep the gateway down.
func openFailure(cfg Config, err error, warnf func(format string, args ...any)) error {
	if isAuthError(err) {
		if cfg.EnableExplicit {
			return fmt.Errorf("surrealdb auth failed: set XYLEM_SURREAL_USER / XYLEM_SURREAL_PASS for %s (anonymous is only valid for unauthenticated servers): %w", cfg.Endpoint, err)
		}
		warnf("surrealdb auth failed (%v), falling back to the file ledger; set XYLEM_SURREAL_USER / XYLEM_SURREAL_PASS, or \"storage.surrealdb.enable\": false to stop trying", err)
		return nil
	}
	warnf("surrealdb store unavailable (%v), falling back to file ledger", err)
	return nil
}
