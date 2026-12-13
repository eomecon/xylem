package store

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	surrealdb "github.com/surrealdb/surrealdb.go/v2"
)

// infoMap runs stmt and returns the first statement result that carries key.
// SurrealDB answers INFO FOR ... with an object, and a `USE NS x; INFO FOR NS`
// batch with two results, so the caller says which key identifies the one it
// wants.
func infoMap(ctx context.Context, t *testing.T, db *surrealdb.DB, stmt, key string) map[string]any {
	t.Helper()
	res, err := surrealdb.Query[map[string]any](ctx, db, stmt, nil)
	if err != nil {
		t.Fatalf("%s: %v", stmt, err)
	}
	if res == nil || len(*res) == 0 {
		t.Fatalf("%s: empty response", stmt)
	}
	for _, r := range *res {
		if r.Error != nil {
			t.Fatalf("%s: %v", stmt, r.Error)
		}
		if _, ok := r.Result[key]; ok {
			return r.Result
		}
	}
	t.Fatalf("%s: no statement result carried %q", stmt, key)
	return nil
}

// TestOpenCreatesNamespaceInTargetNamespace covers the first-boot path: a
// namespace and database that do not exist yet. DEFINE DATABASE defines the
// database inside the *currently selected* namespace, so without a USE NS the
// database is either rejected ("Specify a namespace to use") or created under
// `main`, and every later DEFINE degrades silently — the projection then never
// writes anything, in the most ordinary "fresh namespace" deployment there is.
//
// The existing tests all use an already-created namespace, which is exactly why
// this path went unnoticed.
func TestOpenCreatesNamespaceInTargetNamespace(t *testing.T) {
	endpoint := os.Getenv("XYLEM_SURREAL_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("set XYLEM_SURREAL_TEST_ENDPOINT to run the live namespace test")
	}
	ctx := context.Background()
	// Random on every run: the point is a namespace that has never existed.
	ns := "xylem_ns_test_" + key16(fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()))
	database := "gw_" + key16(fmt.Sprint(time.Now().UnixNano()))

	var warns []string
	warnf := func(format string, args ...any) { warns = append(warns, fmt.Sprintf(format, args...)) }

	sink, err := Open(ctx, Config{
		Enable:    true,
		Endpoint:  endpoint,
		Namespace: ns,
		Database:  database,
	}, warnf)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if sink == nil {
		t.Skip("surrealdb unreachable")
	}
	s := sink.(*surrealSink)
	defer func() {
		// Leave the server as we found it (best effort; needs root).
		_, _ = surrealdb.Query[any](context.Background(), s.db,
			fmt.Sprintf("REMOVE NAMESPACE IF EXISTS `%s`", ns), nil)
		_ = s.Close(ctx)
	}()

	// 1) The setup path must not have degraded quietly. This is the assertion that
	//    fails on the pre-fix code: DEFINE DATABASE ran with no namespace selected
	//    and the query error was dropped, so nothing but this warning showed it.
	for _, w := range warns {
		for _, bad := range []string{"setup failed", "not applied", "definition failed", "statement failed", "Specify a namespace"} {
			if strings.Contains(w, bad) {
				t.Fatalf("connection setup degraded silently: %s", w)
			}
		}
	}

	// 2) The tables must exist in the target database.
	tables, _ := infoMap(ctx, t, s.db, "INFO FOR DB", "tables")["tables"].(map[string]any)
	if tables == nil {
		t.Fatalf("INFO FOR DB carried no tables map")
	}
	t.Logf("INFO FOR DB (%s/%s) tables = %v", ns, database, sortedKeys(tables))
	for _, want := range []string{"config", "auth_token", "toolkit_skill", "trajectory", "step_event", "solved_by"} {
		if _, ok := tables[want]; !ok {
			t.Fatalf("table %q missing from %s/%s; INFO FOR DB tables = %v", want, ns, database, sortedKeys(tables))
		}
	}

	// 3) And the database must be registered under the target namespace — not
	//    under `main`, which is where an unqualified DEFINE DATABASE lands.
	nsInfo := infoMap(ctx, t, s.db, fmt.Sprintf("USE NS `%s`; INFO FOR NS", ns), "databases")
	dbs, _ := nsInfo["databases"].(map[string]any)
	if dbs == nil {
		t.Fatalf("INFO FOR NS carried no databases map")
	}
	t.Logf("INFO FOR NS %s databases = %v", ns, sortedKeys(dbs))
	if _, ok := dbs[database]; !ok {
		t.Fatalf("database %q is not registered in namespace %q; INFO FOR NS databases = %v", database, ns, sortedKeys(dbs))
	}
}

// sortedKeys keeps the INFO FOR ... output stable in test logs.
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
