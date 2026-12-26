package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const (
	usageLog = `INSERT INTO log_lines(service_id,container,stream,line,ts)
		VALUES ('worker','batch','stdout','café 日','2026-11-01T00:00:00Z')`
	usageSDK = `INSERT INTO sdk_logs(service_id,ts,level,severity,message,attributes)
		VALUES ('worker','2026-11-01T00:01:00Z','info',9,'ok','{"q":"🔧"}')`
	usageEvent = `INSERT INTO container_events
		(source_event_id,occurred_at,service_id,environment,event_type,container_name,created_at)
		VALUES ('event-1','2026-11-01T00:02:00Z','worker','production','unpause','batch','2026-11-01T00:02:00Z')`
)

func usageFixture(t *testing.T) *DB {
	t.Helper()

	db := openMigratedThrough(t, "0034")
	execAll(t, db,
		`INSERT INTO services (id,name,strategy,compose_project,compose_dir)
		 VALUES ('worker','Worker','recreate','worker','/srv/worker')`,
		usageLog, usageSDK, usageEvent,
	)

	if _, err := db.MigrateUp(t.Context()); err != nil {
		t.Fatal(err)
	}

	return db
}

// Compare to the pre-counter definition, including SQLite character counts.
func assertUsage(t *testing.T, db *DB) {
	t.Helper()

	const query = `SELECT ready, log_bytes, event_rows,
		COALESCE((SELECT SUM(length(line)+length(container)+length(stream)+length(service_id)+length(ts))
			FROM log_lines), 0) +
		COALESCE((SELECT SUM(length(message)+length(attributes)+length(service_id)+length(ts))
			FROM sdk_logs), 0),
		(SELECT COUNT(*) FROM container_events)
		FROM maintenance_usage`

	var (
		ready                              bool
		logs, events, wantLogs, wantEvents int64
	)

	err := db.read.QueryRowContext(t.Context(), query).Scan(&ready, &logs, &events, &wantLogs, &wantEvents)
	if err != nil {
		t.Fatal(err)
	}

	if !ready || logs != wantLogs || events != wantEvents {
		t.Fatalf("ready=%t, logs/events=%d/%d, want ready and %d/%d", ready, logs, events, wantLogs, wantEvents)
	}
}

func TestMaintenanceUsageBootstrap(t *testing.T) {
	t.Parallel()
	db := usageFixture(t)
	ctx := t.Context()
	store := NewMaintenanceStore(db)

	var untouched bool

	err := db.read.QueryRowContext(ctx,
		"SELECT ready = 0 AND log_bytes = 0 AND event_rows = 0 FROM maintenance_usage",
	).Scan(&untouched)
	if err != nil || !untouched {
		t.Fatalf("expected lazy counter initialization, untouched=%t, err=%v", untouched, err)
	}

	// Both counters are negative before the inherited data is measured.
	execAll(t, db, "DELETE FROM log_lines", "DELETE FROM container_events")

	if err := store.ensureUsage(ctx); err != nil {
		t.Fatal(err)
	}

	assertUsage(t, db)

	execAll(t, db, usageLog, usageSDK, usageEvent)
	assertUsage(t, db)
	execAll(t, db,
		"UPDATE log_lines SET container='batch-worker', stream='stderr', ts='later', line='résumé'",
		"UPDATE sdk_logs SET message='updated', attributes='{}', ts='now'",
		"UPDATE container_events SET expected=1",
	)
	assertUsage(t, db)

	event := model.ContainerEvent{
		SourceEventID: "event-1", OccurredAt: time.Now().UTC(), EventType: "unpause", Environment: "production",
	}
	if err := NewPerformanceStore(db).UpsertContainerEvent(ctx, event); err != nil {
		t.Fatal(err)
	}

	if err := store.ensureUsage(ctx); err != nil {
		t.Fatal(err)
	}

	assertUsage(t, db)

	execAll(t, db, "DELETE FROM sdk_logs", "DELETE FROM container_events", "DELETE FROM log_lines")
	assertUsage(t, db)
}

func TestMaintenanceUsageRollback(t *testing.T) {
	t.Parallel()
	db := usageFixture(t)

	ctx := t.Context()
	if err := NewMaintenanceStore(db).ensureUsage(ctx); err != nil {
		t.Fatal(err)
	}

	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rollbackUsage(t, tx)

	if _, err := tx.ExecContext(ctx, "DELETE FROM container_events; DELETE FROM log_lines; "+usageSDK); err != nil {
		t.Fatal(err)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	assertUsage(t, db)
}

func rollbackUsage(t *testing.T, tx *sql.Tx) {
	t.Helper()

	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		t.Fatal(err)
	}
}

func TestMaintenanceUsageConcurrentBootstrap(t *testing.T) {
	t.Parallel()
	db := usageFixture(t)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	// Hold the single writer until both sweeps have read the old WAL snapshot.
	// Their baselines must be added exactly once, preserving our pending deltas.
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rollbackUsage(t, tx)

	if _, err := tx.ExecContext(ctx, "DELETE FROM container_events; "+usageSDK); err != nil {
		t.Fatal(err)
	}

	const sweeps = 2

	done := make(chan error, sweeps)
	waits := db.sql.Stats().WaitCount

	for range sweeps {
		go func() { done <- NewMaintenanceStore(db).ensureUsage(ctx) }()
	}

	for db.sql.Stats().WaitCount < waits+sweeps {
		select {
		case err := <-done:
			t.Fatalf("bootstrap returned before writer released: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	for range sweeps {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}

	assertUsage(t, db)
}
