package dbstats

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPostgresCollectsBoundedNumericStatistics(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{output: "xact_commit\t120\nxact_rollback\t3\nblks_read\t40\nblks_hit\t900\nstats_reset_epoch\t1700000000\ntg_database false\n" +
		"connections_total\t12\nconnections_active\t3\nconnections_waiting\t1\nmax_connections\t100\ntg_activity false\n" +
		"table_seq_scan\t5\ntable_idx_scan\t60\ndead_tuples\t7\ntg_tables false\n" +
		"index_scans\t60\nindex_tuples_read\t240\ntg_indexes false\n" +
		"checkpoints_timed\t9\nbuffers_checkpoint\t22\ntg_bgwriter false\n" +
		"wal_records\t1000\nwal_fpi\t10\nwal_bytes\t4096\ntg_wal false\n" +
		"42\t10\t125.5\t20\t80\t4\t0\t1\ntg_statements false\n"}

	collector := NewPostgres(PostgresConfig{
		Runner: runner, Container: "postgres-prod", User: "postgres", Database: "warehouse",
		Timeout: time.Second,
	})

	snapshot, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Metrics["xact_commit"].Value != 120 || !snapshot.Metrics["xact_commit"].Cumulative {
		t.Fatalf("xact_commit = %+v", snapshot.Metrics["xact_commit"])
	}
	if snapshot.Metrics["connections_active"].Value != 3 || snapshot.Metrics["connections_active"].Cumulative {
		t.Fatalf("connections_active = %+v", snapshot.Metrics["connections_active"])
	}
	if got := snapshot.Statements["42"]; got.Calls != 10 || got.TotalExecMS != 125.5 || got.TempBlocksWritten != 1 {
		t.Fatalf("statement = %+v", got)
	}

	checkPostgresBatch(t, runner)
}

func checkPostgresBatch(t *testing.T, runner *stubRunner) {
	t.Helper()

	args := []string{
		"exec", "-i", "postgres-prod", "psql", "-X", "-q", "-A", "-t", "-F", "\t",
		"-U", "postgres", "-d", "warehouse", "-f", "-",
	}
	if runner.calls != 1 || runner.name != "docker" || !reflect.DeepEqual(runner.args, args) {
		t.Fatalf("unexpected command (%d calls): %s %v", runner.calls, runner.name, runner.args)
	}

	categories := []string{"database", "activity", "tables", "indexes", "bgwriter", "wal", "statements", "statements_setup"}
	for _, category := range categories {
		if !strings.Contains(runner.input, "/* touchgrass:"+category+" */") ||
			!strings.Contains(runner.input, `\echo tg_`+category+" :ERROR") {
			t.Fatalf("missing query or status for %s", category)
		}
	}

	if strings.Contains(strings.ToLower(runner.input), "query ") || strings.Contains(runner.input, "SELECT query,") {
		t.Fatal("batch exposes raw query text")
	}
}

func TestPostgresStatementScope(t *testing.T) {
	t.Parallel()

	sql := strings.Join(strings.Fields(postgresStatementsQuery), " ")
	for _, clause := range []string{
		"FROM pg_stat_statements(false)",
		"dbid = (SELECT oid FROM pg_database WHERE datname = current_database())",
		"queryid IS NOT NULL",
		"GROUP BY queryid ORDER BY sum(total_exec_time) DESC LIMIT 50",
	} {
		if !strings.Contains(sql, clause) {
			t.Errorf("missing statement collection constraint %q", clause)
		}
	}
}

func TestPostgresOptionalViewsDegradeIndependently(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{output: "xact_commit\t12\ntg_database false\n" +
		"connections_total\t2\ntg_activity false\n" +
		"table_seq_scan\t1\ntg_tables false\n" +
		"index_scans\t1\ntg_indexes false\n" +
		"checkpoints_timed\t1\ntg_bgwriter false\n" +
		"secret\ntg_wal true\ntg_statements true\n" +
		"extension_missing\ntg_statements_setup false\n"}

	snapshot, err := NewPostgres(PostgresConfig{
		Runner: runner, Container: "postgres-prod", User: "postgres", Database: "warehouse",
	}).Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(snapshot.Errors, []string{"postgres_wal_unavailable", "postgres_statements_extension_missing"}) {
		t.Fatalf("errors = %v", snapshot.Errors)
	}
	for _, category := range snapshot.Errors {
		if strings.Contains(category, "SELECT") || strings.Contains(category, "password") {
			t.Fatalf("unsafe error category: %q", category)
		}
	}
}

func TestPostgresRequiredBatchFailure(t *testing.T) {
	t.Parallel()

	for name, runner := range map[string]*stubRunner{
		"process":   {err: errors.New("secret")},
		"query":     {output: "tg_database true\n"},
		"truncated": {output: "xact_commit\t12\n"},
		"empty":     {output: "tg_database false\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := NewPostgres(PostgresConfig{Runner: runner}).Collect(t.Context())
			if err == nil || err.Error() != "postgres_database_unavailable" || runner.calls != 1 {
				t.Fatalf("unexpected failure: %v (%d calls)", err, runner.calls)
			}
		})
	}
}

func TestPostgresStatementBatch(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		result    string
		wantError string
	}{
		{name: "empty", result: "tg_statements false\n"},
		{name: "invalid id", result: "secret\t1\t1\t1\t1\t1\t1\t1\ntg_statements false\n", wantError: "postgres_statements_invalid"},
		{name: "preload", result: "tg_statements true\npreload_required\ntg_statements_setup false\n", wantError: "postgres_statements_preload_required"},
		{name: "setup failed", result: "tg_statements true\ntg_statements_setup true\n", wantError: "postgres_statements_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runner := &stubRunner{output: "xact_commit\t12\ntg_database false\ntg_activity true\n" +
				"table_seq_scan\t5\ntg_tables false\ntg_indexes true\ntg_bgwriter true\ntg_wal true\n" + tc.result}

			snapshot, err := NewPostgres(PostgresConfig{Runner: runner, Address: "db.internal:5433"}).Collect(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			want := []string{"postgres_activity_unavailable", "postgres_indexes_unavailable", "postgres_bgwriter_unavailable", "postgres_wal_unavailable"}
			if tc.wantError != "" {
				want = append(want, tc.wantError)
			}

			if !reflect.DeepEqual(snapshot.Errors, want) || len(snapshot.Statements) != 0 || snapshot.Metrics["table_seq_scan"].Value != 5 {
				t.Fatalf("unexpected snapshot: %+v", snapshot)
			}
		})
	}
}

func TestCounterDeltaStartsNewBaselineAfterReset(t *testing.T) {
	t.Parallel()

	if delta, reset, valid := CounterDelta(120, 100, true); delta != 20 || reset || !valid {
		t.Fatalf("normal delta = %v, %v, %v", delta, reset, valid)
	}
	if delta, reset, valid := CounterDelta(5, 120, true); delta != 0 || !reset || valid {
		t.Fatalf("reset delta = %v, %v, %v", delta, reset, valid)
	}
	if delta, reset, valid := CounterDelta(5, 0, false); delta != 0 || reset || valid {
		t.Fatalf("initial delta = %v, %v, %v", delta, reset, valid)
	}
}

func TestPostgresDatabaseOnlyScope(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{output: "xact_commit\t12\ntg_database false\n" +
		"connections_total\t2\ntg_activity false\ntable_seq_scan\t1\ntg_tables false\n" +
		"index_scans\t1\ntg_indexes false\ntg_statements false\n"}
	collector := NewPostgres(PostgresConfig{
		Container: "pg", User: "monitor", Database: "billing", DatabaseOnly: true, Runner: runner,
	})

	snapshot, err := collector.Collect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(runner.input, "datname = current_database() AND pid <> pg_backend_pid()") ||
		strings.Contains(runner.input, "pg_stat_wal") || strings.Contains(runner.input, "pg_stat_bgwriter") ||
		len(snapshot.Errors) != 0 {
		t.Fatalf("database-only scope was not enforced, errors %v", snapshot.Errors)
	}
}
