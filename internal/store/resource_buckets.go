package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// SaveResources writes a local inventory pass atomically. A second pass in
// the same UTC minute replaces that observation instead of double-counting.
func (db *DB) SaveResources(ctx context.Context, samples []model.ResourceSample) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning resource pass: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var newest time.Time
	for _, sample := range samples {
		if sample.At.After(newest) {
			newest = sample.At
		}

		if err := saveResource(ctx, tx, sample); err != nil {
			return err
		}
	}

	if newest.IsZero() {
		newest = time.Now()
	}

	if err := trimResources(ctx, tx, newest.Unix()/60); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing resource pass: %w", err)
	}

	return nil
}

func saveResource(ctx context.Context, tx *sql.Tx, s model.ResourceSample) error {
	const target = `INSERT INTO resource_targets(target,generation,service,name,last_seen)
 VALUES(?,?,?,?,?) ON CONFLICT(target,generation,service) DO UPDATE SET
 name=excluded.name,last_seen=MAX(last_seen,excluded.last_seen) RETURNING key`

	var key int64

	minute := s.At.Unix() / 60
	if err := tx.QueryRowContext(ctx, target, s.ID, s.Generation, s.ServiceID, s.Name, minute).Scan(&key); err != nil {
		return fmt.Errorf("saving resource target: %w", err)
	}

	const insert = `INSERT OR REPLACE INTO resource_buckets
 VALUES(?1,?2,1,?3,?4,?5,?6,?7,?8,?9,?3 IS NOT NULL,?4 IS NOT NULL,?5 IS NOT NULL,?6 IS NOT NULL,?9 IS NOT NULL)`
	if _, err := tx.ExecContext(ctx, insert, key, minute, s.CPU, s.Memory, s.Anon, s.Cache, s.Limit, s.OOM, s.WriteBPS); err != nil {
		return fmt.Errorf("saving resource minute: %w", err)
	}

	return nil
}

const rollResourceHours = `INSERT INTO resource_buckets
 SELECT owner,minute-minute%60,60,SUM(cpu),SUM(memory),SUM(anon),SUM(cache),MAX(memory_limit),MAX(oom),SUM(writes),
 SUM(ncpu),SUM(nmemory),SUM(nanon),SUM(ncache),SUM(nwrites)
 FROM resource_buckets WHERE span=1 AND minute<=? GROUP BY owner,minute-minute%60
 ON CONFLICT(owner,span,minute) DO UPDATE SET
 cpu=IFNULL(cpu,0)+IFNULL(excluded.cpu,0),
 memory=IFNULL(memory,0)+IFNULL(excluded.memory,0),
 anon=IFNULL(anon,0)+IFNULL(excluded.anon,0),
 cache=IFNULL(cache,0)+IFNULL(excluded.cache,0),
 memory_limit=COALESCE(excluded.memory_limit,memory_limit),
 oom=COALESCE(excluded.oom,oom),
 writes=IFNULL(writes,0)+IFNULL(excluded.writes,0),
 ncpu=ncpu+excluded.ncpu,nmemory=nmemory+excluded.nmemory,nanon=nanon+excluded.nanon,
 ncache=ncache+excluded.ncache,nwrites=nwrites+excluded.nwrites`

func trimResources(ctx context.Context, tx *sql.Tx, minute int64) error {
	// Budget 24 MiB at 192 logical bytes per bucket incl. indexes, and
	// 8 MiB at 4 KiB per generation incl. up to three notification states.
	const day = 24 * 60
	for _, step := range []struct {
		query string
		arg   int64
	}{
		{"DELETE FROM resource_targets WHERE last_seen<=?", minute - 7*day},
		{"DELETE FROM resource_targets WHERE key IN (SELECT key FROM resource_targets ORDER BY last_seen DESC LIMIT -1 OFFSET ?)", 2048},
		{"DELETE FROM resource_buckets WHERE minute<=?", minute - 7*day},
		{rollResourceHours, minute - day},
		{"DELETE FROM resource_buckets WHERE span=1 AND minute<=?", minute - day},
		{`DELETE FROM resource_buckets WHERE (owner,span,minute) IN
    (SELECT owner,span,minute FROM resource_buckets ORDER BY minute LIMIT
    (SELECT MAX(0,COUNT(*)-?) FROM resource_buckets))`, 131072},
	} {
		if _, err := tx.ExecContext(ctx, step.query, step.arg); err != nil {
			return fmt.Errorf("rolling resource buckets: %w", err)
		}
	}

	return nil
}

const selectResources = `SELECT target,name,service,generation,minute,cpu/ncpu,
 CAST(memory/nmemory AS INTEGER),CAST(anon/nanon AS INTEGER),CAST(cache/ncache AS INTEGER),
 memory_limit,oom,writes/nwrites, `

const resourceJoin = ` FROM resource_targets t JOIN resource_buckets b ON b.owner=t.key `

// Resources returns chronological history for one local target. Empty id
// selects the most recent minute of each target, including unmanaged ones.
// Callers must authorize the requested scope before exposing samples.
func (db *DB) Resources(ctx context.Context, id string, since time.Time) ([]model.ResourceSample, error) {
	q := rowQuery[model.ResourceSample]{
		what:  "resource buckets",
		query: selectResources + "NULL" + resourceJoin + "WHERE target=? AND minute>=? ORDER BY minute,t.key LIMIT 4096",
		args:  []any{id, since.Unix() / 60}, scan: scanResource,
	}
	if id == "" {
		// The primary key ties the baseline to the same generation and service.
		// Missing minutes or unreadable counters intentionally produce NULL.
		const growth = `CAST(b.anon - (SELECT prior.anon FROM resource_buckets prior
   WHERE prior.owner=b.owner AND prior.span=1 AND prior.minute=b.minute-30) AS INTEGER)`

		q.query = selectResources + growth + resourceJoin + `WHERE span=1 AND minute=t.last_seen AND minute>=?
   AND t.key=(SELECT key FROM resource_targets WHERE target=t.target ORDER BY last_seen DESC,key DESC LIMIT 1)
   ORDER BY target`
		q.args = []any{since.Unix() / 60}
	}

	return queryRows(ctx, db.read, q)
}

func scanResource(row scanner) (model.ResourceSample, error) {
	var (
		s      model.ResourceSample
		minute int64
	)

	err := row.Scan(&s.ID, &s.Name, &s.ServiceID, &s.Generation, &minute, &s.CPU,
		&s.Memory, &s.Anon, &s.Cache, &s.Limit, &s.OOM, &s.WriteBPS, &s.AnonGrowth)
	if err != nil {
		return s, fmt.Errorf("scanning resource bucket: %w", err)
	}

	s.At = time.Unix(minute*60, 0).UTC()

	return s, nil
}

// ResourceAlertMinutes covers the five current minutes and prior hour.
const ResourceAlertMinutes = 65

// ResourceAlertHistory returns only the counters used for alert decisions.
// Matching the full target key and minute span lets SQLite seek directly
// into one generation's 65-minute window without sorting its full history.
func (db *DB) ResourceAlertHistory(ctx context.Context, sample model.ResourceSample) ([]model.ResourceSample, error) {
	const query = `SELECT minute,cpu/ncpu,CAST(anon/nanon AS INTEGER),writes/nwrites
 FROM resource_buckets
 WHERE owner=(SELECT key FROM resource_targets WHERE target=? AND generation=? AND service=?)
 AND span=1 AND minute BETWEEN ? AND ? ORDER BY minute`

	end := sample.At.Unix() / 60

	rows, err := db.read.QueryContext(ctx, query,
		sample.ID, sample.Generation, sample.ServiceID, end-ResourceAlertMinutes+1, end,
	)
	if err != nil {
		return nil, fmt.Errorf("querying alert history: %w", err)
	}

	defer func() { _ = rows.Close() }()

	history := make([]model.ResourceSample, 0, ResourceAlertMinutes)

	for rows.Next() {
		var minute int64

		history = append(history, model.ResourceSample{
			ID: sample.ID, Generation: sample.Generation, ServiceID: sample.ServiceID,
		})

		row := &history[len(history)-1]
		if err := rows.Scan(&minute, &row.CPU, &row.Anon, &row.WriteBPS); err != nil {
			return nil, fmt.Errorf("scanning alert history: %w", err)
		}

		row.At = time.Unix(minute*60, 0).UTC()
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating alert history: %w", err)
	}

	return history, nil
}
