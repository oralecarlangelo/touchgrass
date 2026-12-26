package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// ErrCollectorCursorNotFound reports an unknown collector source.
var ErrCollectorCursorNotFound = errors.New("store: collector cursor not found")

// CursorStore persists native-source progress and health.
type CursorStore struct {
	db *DB
}

// NewCursorStore builds a CursorStore on db.
func NewCursorStore(db *DB) *CursorStore {
	return &CursorStore{db: db}
}

// Get returns one collector cursor.
func (s *CursorStore) Get(ctx context.Context, source string) (model.CollectorCursor, error) {
	var (
		cursor                    model.CollectorCursor
		lastRecorded, lastSuccess sql.NullString
		updatedRaw                string
	)

	err := s.db.read.QueryRowContext(ctx, `SELECT source, identity, offset, last_recorded_at,
		last_success_at, last_error, dropped_records, coverage_complete, effective_interval_secs, updated_at
		FROM collector_cursors WHERE source = ?`, source).Scan(
		&cursor.Source, &cursor.Identity, &cursor.Offset, &lastRecorded,
		&lastSuccess, &cursor.LastError, &cursor.DroppedRecords, &cursor.CoverageComplete,
		&cursor.EffectiveIntervalSecs, &updatedRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.CollectorCursor{}, fmt.Errorf("%w: %s", ErrCollectorCursorNotFound, source)
	}
	if err != nil {
		return model.CollectorCursor{}, fmt.Errorf("getting collector cursor: %w", err)
	}

	if cursor.LastRecordedAt, err = zeroTime(lastRecorded, "last_recorded_at"); err != nil {
		return model.CollectorCursor{}, err
	}
	if cursor.LastSuccessAt, err = zeroTime(lastSuccess, "last_success_at"); err != nil {
		return model.CollectorCursor{}, err
	}
	if cursor.UpdatedAt, err = parseTime(updatedRaw, "updated_at"); err != nil {
		return model.CollectorCursor{}, err
	}

	return cursor, nil
}

// Upsert replaces one source cursor idempotently.
func (s *CursorStore) Upsert(ctx context.Context, cursor model.CollectorCursor) error {
	if cursor.Source == "" {
		return errors.New("upserting collector cursor: source is required")
	}

	_, err := s.db.sql.ExecContext(ctx, `INSERT INTO collector_cursors (
		source, identity, offset, last_recorded_at, last_success_at, last_error, dropped_records,
		coverage_complete, effective_interval_secs, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(source) DO UPDATE SET
		identity = excluded.identity,
		offset = excluded.offset,
		last_recorded_at = excluded.last_recorded_at,
		last_success_at = excluded.last_success_at,
		last_error = excluded.last_error,
		dropped_records = excluded.dropped_records,
		coverage_complete = excluded.coverage_complete,
		effective_interval_secs = excluded.effective_interval_secs,
		updated_at = excluded.updated_at`,
		cursor.Source, cursor.Identity, cursor.Offset, nullableTime(cursor.LastRecordedAt),
		nullableTime(cursor.LastSuccessAt), cursor.LastError, cursor.DroppedRecords,
		boolInteger(cursor.CoverageComplete), cursor.EffectiveIntervalSecs,
		formatTime(time.Now()),
	)
	if err != nil {
		return fmt.Errorf("upserting collector cursor: %w", err)
	}

	return nil
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}

	return formatTime(value)
}

func zeroTime(raw sql.NullString, column string) (time.Time, error) {
	if !raw.Valid {
		return time.Time{}, nil
	}

	return parseTime(raw.String, column)
}

// MaintenanceStore performs one bounded retention and checkpoint pass.
type MaintenanceStore struct {
	db *DB
}

// NewMaintenanceStore builds a MaintenanceStore on db.
func NewMaintenanceStore(db *DB) *MaintenanceStore {
	return &MaintenanceStore{db: db}
}

type retentionTarget struct {
	table     string
	key       string
	timestamp string
	retention time.Duration
	predicate string
}

type storageClass struct {
	name    string
	limit   int64
	targets []retentionTarget
}

type budgetRetentionPass struct {
	classes    []storageClass
	classBytes map[string]int64
	batchSize  int
}

const (
	containerEventsTable          = "container_events"
	containerEventsTimestamp      = "occurred_at"
	routineContainerExecRetention = 24 * time.Hour
)

// Run enforces age limits in bounded batches per retention target, checks
// budgets, and attempts a passive WAL checkpoint. Audit rows are deliberately
// excluded.
func (s *MaintenanceStore) Run(ctx context.Context, policy model.MaintenancePolicy) (model.MaintenanceResult, error) {
	policy = normalizeMaintenancePolicy(policy)
	result := model.MaintenanceResult{
		RanAt: policy.Now, MaxBytes: policy.MaxBytes,
		DeletedByTable: map[string]int64{}, ClassBytes: map[string]int64{},
	}

	targets := []retentionTarget{
		{table: "log_lines", timestamp: "ts", retention: policy.RetentionLogs},
		{table: "sdk_logs", timestamp: "ts", retention: policy.RetentionSDKLogs},
		{table: "occurrences", timestamp: "created_at", retention: policy.RetentionErrors},
		{table: "issues", timestamp: "last_seen", retention: policy.RetentionErrors},
		{table: "metrics", timestamp: "sampled_at", retention: policy.RetentionMetrics},
		{table: "host_samples", timestamp: "sampled_at", retention: policy.RetentionMetrics},
		{table: "container_samples", timestamp: "sampled_at", retention: policy.RetentionMetrics},
		{table: "notifications", timestamp: "created_at", retention: policy.RetentionNotifications},
		{table: "deploy_probes", timestamp: "sampled_at", retention: policy.RetentionDeploys},
		{table: "deploys", timestamp: "created_at", retention: policy.RetentionDeploys},
		{table: "db_jobs", timestamp: "created_at", retention: policy.RetentionDeploys},
		{table: "http_metric_buckets", timestamp: "bucket_start", retention: policy.RetentionPerformance},
		{table: "postgres_metric_buckets", timestamp: "bucket_start", retention: policy.RetentionPerformance},
		{table: "postgres_statement_buckets", timestamp: "bucket_start", retention: policy.RetentionPerformance},
		{table: "redis_metric_buckets", timestamp: "bucket_start", retention: policy.RetentionPerformance},
		{table: "log_volume_buckets", timestamp: "bucket_start", retention: policy.RetentionPerformance},
		{table: "performance_hourly_rollups", timestamp: "bucket_start", retention: policy.RetentionPerformanceHourly},
		{table: "security_observations", timestamp: "observed_at", retention: policy.RetentionSecurityObservations},
		{
			table: containerEventsTable, timestamp: containerEventsTimestamp, retention: routineContainerExecRetention,
			predicate: "event_type IN ('exec_create', 'exec_start', 'exec_die', 'exec_detach')",
		},
		{table: containerEventsTable, timestamp: containerEventsTimestamp, retention: policy.RetentionContainerEvents},
		{table: "security_findings", timestamp: "resolved_at", retention: policy.RetentionSecurityFindings, predicate: "status = 'resolved'"},
		{table: "container_instances", key: "rowid", timestamp: "last_seen_at", retention: policy.RetentionSecurityFindings, predicate: "current = 0 AND present = 0 AND NOT EXISTS (SELECT 1 FROM security_findings sf WHERE sf.container_id = container_instances.container_id AND sf.status IN ('open','acknowledged','suppressed'))"},
		{table: "performance_ingest_batches", timestamp: "bucket_start", retention: policy.RetentionPerformance},
	}

	if err := s.applyAgeRetention(ctx, targets, policy, &result); err != nil {
		return result, err
	}

	if err := s.ensureUsage(ctx); err != nil {
		return result, err
	}

	if err := s.trimLogBudget(ctx, policy, &result); err != nil {
		return result, err
	}

	classBytes := result.ClassBytes
	if err := s.measureClasses(ctx, classBytes); err != nil {
		return result, err
	}
	classes := []storageClass{
		{name: "logs", limit: policy.LogMaxBytes},
		{name: "performance", limit: policy.PerformanceMaxBytes, targets: []retentionTarget{
			{table: "metrics", timestamp: "sampled_at"},
			{table: "host_samples", timestamp: "sampled_at"},
			{table: "container_samples", timestamp: "sampled_at"},
			{table: "http_metric_buckets", timestamp: "bucket_start"},
			{table: "postgres_metric_buckets", timestamp: "bucket_start"},
			{table: "postgres_statement_buckets", timestamp: "bucket_start"},
			{table: "redis_metric_buckets", timestamp: "bucket_start"},
			{table: "log_volume_buckets", timestamp: "bucket_start"},
			{table: "performance_hourly_rollups", timestamp: "bucket_start"},
			{table: "performance_ingest_batches", timestamp: "bucket_start"},
		}},
		{name: "issues", limit: policy.IssueMaxBytes, targets: []retentionTarget{
			{table: "occurrences", timestamp: "created_at"}, {table: "issues", timestamp: "last_seen"},
		}},
		{name: "administrative", limit: policy.AdministrativeMaxBytes, targets: []retentionTarget{
			{table: "notifications", timestamp: "created_at"},
			{table: "deploy_probes", timestamp: "sampled_at"},
			{table: "deploys", timestamp: "created_at"},
			{table: "db_jobs", timestamp: "created_at"},
		}},
		{name: "security", limit: model.DefaultSecurityClassMaxBytes, targets: []retentionTarget{
			{table: "security_observations", timestamp: "observed_at"},
			{table: "security_findings", timestamp: "resolved_at", predicate: "status = 'resolved'"},
			{table: "container_instances", key: "rowid", timestamp: "last_seen_at", predicate: "current = 0 AND present = 0 AND NOT EXISTS (SELECT 1 FROM security_findings sf WHERE sf.container_id = container_instances.container_id AND sf.status IN ('open','acknowledged','suppressed'))"},
		}},
	}

	pass := budgetRetentionPass{classes: classes, classBytes: classBytes, batchSize: policy.BatchSize}
	if err := s.applyBudgetRetention(ctx, pass, &result); err != nil {
		return result, err
	}
	// Only budget deletions can invalidate the post-age measurements.
	if len(classBytes) < len(classes) {
		if err := s.measureClasses(ctx, classBytes); err != nil {
			return result, err
		}
	}
	// Shared events expire by age. Count them toward both pressure signals
	// after trimming so an exec backlog cannot evict lifecycle events,
	// observations, findings or unrelated performance samples.
	var eventRows int64
	if err := s.db.read.QueryRowContext(ctx, "SELECT event_rows FROM maintenance_usage WHERE ready=1").Scan(&eventRows); err != nil {
		return result, fmt.Errorf("reading event usage: %w", err)
	}

	classBytes["performance"] += eventRows * 128
	classBytes["security"] += eventRows * 192

	for _, class := range classes {
		if classBytes[class.name] > class.limit {
			result.OverBudgetClasses = append(result.OverBudgetClasses, class.name)
		}
	}
	slices.Sort(result.OverBudgetClasses)

	result.WALCheckpointAttempted = true
	if err := s.db.sql.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").Scan(
		&result.WALBusy, &result.WALLogFrames, &result.WALCheckpointedFrames,
	); err != nil {
		return result, fmt.Errorf("checkpointing sqlite WAL: %w", err)
	}

	if err := s.releaseFreePages(ctx, &result); err != nil {
		return result, err
	}

	databaseBytes, err := s.databaseBytes(ctx)
	if err != nil {
		return result, err
	}

	result.DatabaseBytes = databaseBytes
	result.OverBudget = result.DatabaseBytes > policy.MaxBytes || len(result.OverBudgetClasses) > 0

	return result, nil
}

// incrementalVacuumPages caps one sweep's release. At the usual 4 KiB page that
// is ~8 MiB per sweep, so a default five-minute interval gives back ~96 MiB an
// hour without ever holding the write lock long enough to stall a sampler.
const incrementalVacuumPages = 2000

// releaseFreePages hands pages the retention deletes freed back to the
// filesystem, in a bounded step, and records the mode it found.
//
// Deleting rows alone never shrinks a SQLite file: the pages go on the freelist
// and are reused. That is why a GRID host stayed at 935 MB. With
// auto_vacuum=incremental this call releases them; with auto_vacuum=none it
// reports the mode and changes nothing, because switching an existing database
// needs a full VACUUM that rewrites the whole file — far too long to run
// unattended inside a sweep.
func (s *MaintenanceStore) releaseFreePages(ctx context.Context, result *model.MaintenanceResult) error {
	var mode int64
	if err := s.db.read.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return fmt.Errorf("reading sqlite auto_vacuum mode: %w", err)
	}

	result.AutoVacuum = autoVacuumName(mode)

	before, err := s.freelistPages(ctx)
	if err != nil {
		return err
	}

	if result.AutoVacuum != autoVacuumIncremental || before == 0 {
		result.FreelistPages = before

		return nil
	}

	if _, err := s.db.sql.ExecContext(ctx,
		fmt.Sprintf("PRAGMA incremental_vacuum(%d)", incrementalVacuumPages),
	); err != nil {
		return fmt.Errorf("releasing sqlite free pages: %w", err)
	}

	after, err := s.freelistPages(ctx)
	if err != nil {
		return err
	}

	result.FreelistPages = after
	if before > after {
		result.VacuumedPages = before - after
	}

	return nil
}

// freelistPages counts the pages SQLite holds free inside the file.
func (s *MaintenanceStore) freelistPages(ctx context.Context) (int64, error) {
	var pages int64
	if err := s.db.read.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&pages); err != nil {
		return 0, fmt.Errorf("reading sqlite freelist count: %w", err)
	}

	return pages, nil
}

const (
	autoVacuumNone        = "none"
	autoVacuumFull        = "full"
	autoVacuumIncremental = "incremental"
)

// autoVacuumName names the PRAGMA auto_vacuum value (0 none, 1 full, 2 incremental).
func autoVacuumName(mode int64) string {
	switch mode {
	case 1:
		return autoVacuumFull
	case 2:
		return autoVacuumIncremental
	default:
		return autoVacuumNone
	}
}

func (s *MaintenanceStore) applyAgeRetention(
	ctx context.Context,
	targets []retentionTarget,
	policy model.MaintenancePolicy,
	result *model.MaintenanceResult,
) error {
	for _, target := range targets {
		if target.retention <= 0 {
			continue
		}

		limit := policy.BatchSize
		if target.table == containerEventsTable && target.predicate != "" {
			// Only accelerate the 24-hour expiry of routine exec events.
			limit *= policy.CatchUpBatches
		}

		deleted, err := s.deleteBefore(ctx, target, policy.Now.Add(-target.retention), limit)
		if err != nil {
			return err
		}

		if deleted > 0 {
			result.DeletedByTable[target.table] += deleted
			result.DeletedRows += deleted
		}
	}

	return nil
}

func (s *MaintenanceStore) applyBudgetRetention(
	ctx context.Context,
	pass budgetRetentionPass,
	result *model.MaintenanceResult,
) error {
	changed := map[string]bool{}
	for _, class := range pass.classes {
		if pass.classBytes[class.name] <= class.limit {
			continue
		}

		for _, target := range class.targets {
			deleted, err := s.deleteOldest(ctx, target, pass.batchSize)
			if err != nil {
				return err
			}

			if deleted > 0 {
				changed[class.name] = true
				result.DeletedByTable[target.table] += deleted
				result.DeletedRows += deleted
			}
		}
	}

	for name := range changed {
		delete(pass.classBytes, name)
	}
	return nil
}

func normalizeMaintenancePolicy(policy model.MaintenancePolicy) model.MaintenancePolicy {
	if policy.Now.IsZero() {
		policy.Now = time.Now().UTC()
	}
	if policy.BatchSize <= 0 || policy.BatchSize > model.MaximumMaintenanceBatch {
		policy.BatchSize = model.MaximumMaintenanceBatch
	}

	policy.CatchUpBatches = min(max(policy.CatchUpBatches, 1), model.MaximumCatchUpBatches)
	if policy.MaxBytes <= 0 {
		policy.MaxBytes = model.DefaultSQLiteMaxBytes
	}
	if policy.LogMaxBytes <= 0 {
		policy.LogMaxBytes = model.DefaultLogClassMaxBytes
	}
	if policy.PerformanceMaxBytes <= 0 {
		policy.PerformanceMaxBytes = model.DefaultPerformanceClassMaxBytes
	}
	if policy.IssueMaxBytes <= 0 {
		policy.IssueMaxBytes = model.DefaultIssueClassMaxBytes
	}
	if policy.AdministrativeMaxBytes <= 0 {
		policy.AdministrativeMaxBytes = model.DefaultAdministrativeClassMaxBytes
	}

	return policy
}

// deleteBefore removes at most limit rows of target older than cutoff, oldest
// first. The rows are picked on a read connection, so a target with nothing
// to trim never takes the write lock and no scan runs while it is held.
func (s *MaintenanceStore) deleteBefore(
	ctx context.Context,
	target retentionTarget,
	cutoff time.Time,
	limit int,
) (int64, error) {
	guard := target.timestamp + " < ?"
	if target.predicate != "" {
		guard += " AND " + target.predicate
	}

	key := target.keyColumn()
	//nolint:gosec // targets are fixed internal metadata, never request input.
	query := fmt.Sprintf(`SELECT %s FROM %s WHERE %s ORDER BY %s, %s LIMIT ?`,
		key, target.table, guard, target.timestamp, key)
	stamp := formatFixedTime(cutoff)

	keys, err := s.selectKeys(ctx, target, query, stamp, limit)
	if err != nil {
		return 0, err
	}

	return s.deleteKeys(ctx, target, keys, guard, stamp)
}

// deleteOldest removes at most limit of target's oldest rows for a storage
// class that is over its byte budget.
func (s *MaintenanceStore) deleteOldest(ctx context.Context, target retentionTarget, limit int) (int64, error) {
	where := ""
	if target.predicate != "" {
		where = " WHERE " + target.predicate
	}

	key := target.keyColumn()
	//nolint:gosec // targets are fixed internal metadata, never request input.
	query := fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY %s, %s LIMIT ?`,
		key, target.table, where, target.timestamp, key)

	keys, err := s.selectKeys(ctx, target, query, limit)
	if err != nil {
		return 0, err
	}

	return s.deleteKeys(ctx, target, keys, target.predicate)
}

// selectKeys reads the row keys one retention pass will delete.
func (s *MaintenanceStore) selectKeys(
	ctx context.Context,
	target retentionTarget,
	query string,
	args ...any,
) ([]int64, error) {
	return queryRows(ctx, s.db.read, rowQuery[int64]{
		what: target.table + " retention keys", query: query, args: args,
		scan: func(row scanner) (int64, error) {
			var key int64
			if err := row.Scan(&key); err != nil {
				return 0, fmt.Errorf("scanning %s retention key: %w", target.table, err)
			}

			return key, nil
		},
	})
}

// deleteKeys deletes the picked rows by key in short transactions of at most
// trimChunkRows rows. guard is re-checked inside each DELETE because a row
// can change between the read that picked it and the write that removes it.
func (s *MaintenanceStore) deleteKeys(
	ctx context.Context,
	target retentionTarget,
	keys []int64,
	guard string,
	guardArgs ...any,
) (int64, error) {
	var total int64

	for chunk := range slices.Chunk(keys, trimChunkRows) {
		args := make([]any, 0, len(chunk)+len(guardArgs))
		for _, key := range chunk {
			args = append(args, key)
		}

		args = append(args, guardArgs...)

		condition := ""
		if guard != "" {
			condition = " AND " + guard
		}
		//nolint:gosec // targets are fixed internal metadata, never request input.
		statement := fmt.Sprintf(`DELETE FROM %s WHERE %s IN (%s)%s`,
			target.table, target.keyColumn(), placeholders(len(chunk)), condition)

		res, err := s.db.sql.ExecContext(ctx, statement, args...)
		if err != nil {
			return total, fmt.Errorf("trimming %s: %w", target.table, err)
		}

		deleted, err := res.RowsAffected()
		if err != nil {
			return total, fmt.Errorf("counting trimmed %s: %w", target.table, err)
		}

		total += deleted
	}

	return total, nil
}

// keyColumn names the integer key retention deletes by.
func (t retentionTarget) keyColumn() string {
	if t.key == "" {
		return "id"
	}

	return t.key
}

func (s *MaintenanceStore) databaseBytes(ctx context.Context) (int64, error) {
	var pageCount, pageSize int64
	if err := s.db.read.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pageCount); err != nil {
		return 0, fmt.Errorf("reading sqlite page count: %w", err)
	}

	if err := s.db.read.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
		return 0, fmt.Errorf("reading sqlite page size: %w", err)
	}

	return pageCount * pageSize, nil
}

func (s *MaintenanceStore) measureClasses(ctx context.Context, result map[string]int64) error {
	queries := map[string]string{
		"logs": `SELECT log_bytes FROM maintenance_usage WHERE ready=1`,
		"performance": `SELECT
			(SELECT COUNT(*) * 128 FROM metrics) +
			(SELECT COUNT(*) * 96 FROM host_samples) +
			(SELECT COUNT(*) * 128 FROM container_samples) +
			(SELECT COUNT(*) * 256 FROM http_metric_buckets) +
			(SELECT COUNT(*) * 96 FROM postgres_metric_buckets) +
			(SELECT COUNT(*) * 160 FROM postgres_statement_buckets) +
			(SELECT COUNT(*) * 96 FROM redis_metric_buckets) +
			(SELECT COUNT(*) * 80 FROM log_volume_buckets) +
			(SELECT COUNT(*) * 256 FROM performance_hourly_rollups) +
			(SELECT COUNT(*) * 96 FROM performance_ingest_batches)`,
		"issues": `SELECT
			COALESCE((SELECT SUM(length(type)+length(message)+length(stack)+length(breadcrumbs)+length(service_id)) FROM occurrences), 0) +
			COALESCE((SELECT SUM(length(title)+length(fingerprint)+length(service_id)) FROM issues), 0)`,
		"administrative": `SELECT
			COALESCE((SELECT SUM(length(title)+length(body)+length(kind)+length(service_id)) FROM notifications), 0) +
			(SELECT COUNT(*) * 128 FROM deploys) +
			(SELECT COUNT(*) * 48 FROM deploy_probes) +
			COALESCE((SELECT SUM(length(target)+length(detail)+length(kind)+length(status)) FROM db_jobs), 0)`,
		"security": `SELECT
			COALESCE((SELECT SUM(length(container_id)+length(rule_id)+length(category)+length(severity)+length(confidence)+length(evidence_json)+length(observed_at)) FROM security_observations), 0) +
			COALESCE((SELECT SUM(length(fingerprint)+length(container_id)+length(rule_id)+length(evidence_json)+length(opened_at)+length(last_seen_at)) FROM security_findings), 0) +
			COALESCE((SELECT SUM(length(container_id)+length(name)+length(image)+length(image_id)+length(status)+length(inspection_json)+length(last_seen_at)) FROM container_instances), 0)`,
	}

	for name, query := range queries {
		if _, measured := result[name]; measured {
			continue
		}
		var bytes int64
		if err := s.db.read.QueryRowContext(ctx, query).Scan(&bytes); err != nil {
			return fmt.Errorf("measuring %s storage class: %w", name, err)
		}
		result[name] = bytes
	}

	return nil
}
