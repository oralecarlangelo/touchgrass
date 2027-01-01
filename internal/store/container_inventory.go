package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// ErrContainerNotFound reports an unknown durable container identity.
var ErrContainerNotFound = errors.New("store: container not found")

const containerColumns = `container_id, name, image, image_id, state, status,
	compose_project, compose_service, service_id, classification, current, present,
	first_seen_at, last_seen_at, absent_at, image_fingerprint,
	configuration_fingerprint, inspection_json, cpu_percent, mem_bytes, mem_limit, restarts, metrics_sampled_at`

// ContainerStore persists lifecycle identity and authoritative inventory state.
type ContainerStore struct {
	db *DB
}

// NewContainerStore builds a container inventory store.
func NewContainerStore(db *DB) *ContainerStore {
	return &ContainerStore{db: db}
}

// Reconcile persists one inventory batch atomically. Missing instances are
// marked absent only when the batch is complete.
func (s *ContainerStore) Reconcile(ctx context.Context, batch model.InventoryBatch) error {
	if batch.ObservedAt.IsZero() {
		batch.ObservedAt = time.Now().UTC()
	}
	if err := validateInventoryBatch(batch); err != nil {
		return err
	}

	tx, err := s.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning container reconciliation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	observedAt := formatTime(batch.ObservedAt)
	if batch.Complete {
		if _, err := tx.ExecContext(ctx, `UPDATE container_instances
			SET current = 1, present = 0, absent_at = COALESCE(absent_at, ?), updated_at = ?
			WHERE current = 1 AND classification IN ('managed','approved_observed','missing_expected')`, observedAt, observedAt); err != nil {
			return fmt.Errorf("marking expected containers absent: %w", err)
		}
		missingCutoff := batch.ObservedAt.Add(-batch.MissingGrace)
		if _, err := tx.ExecContext(ctx, `UPDATE container_instances
			SET classification = 'missing_expected', updated_at = ?
			WHERE current = 1 AND present = 0 AND classification IN ('managed','approved_observed')
			AND absent_at <= ?`, observedAt, formatTime(missingCutoff)); err != nil {
			return fmt.Errorf("promoting absent expected containers after grace period: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE container_instances
			SET current = 0, present = 0, absent_at = ?, updated_at = ?
			WHERE current = 1 AND classification IN ('unknown','ignored')`, observedAt, observedAt); err != nil {
			return fmt.Errorf("retiring unseen observed containers: %w", err)
		}
	}

	for _, instance := range batch.Instances {
		if _, err := tx.ExecContext(ctx, `UPDATE container_instances
			SET current = 0, present = 0, absent_at = ?, updated_at = ?
			WHERE name = ? AND container_id <> ? AND current = 1`,
			observedAt, observedAt, instance.Name, instance.ID); err != nil {
			return fmt.Errorf("retiring reused container name %q: %w", instance.Name, err)
		}

		if err := upsertContainer(ctx, tx, instance, batch.ObservedAt); err != nil {
			return err
		}
	}
	if batch.Complete {
		if _, err := tx.ExecContext(ctx, `UPDATE container_instances AS missing SET current = 0, updated_at = ?
			WHERE missing.current = 1 AND missing.present = 0 AND missing.classification = 'missing_expected'
			AND EXISTS (SELECT 1 FROM container_instances AS replacement
				WHERE replacement.current = 1 AND replacement.present = 1
				AND replacement.container_id <> missing.container_id
				AND ((missing.service_id <> '' AND replacement.service_id = missing.service_id)
					OR (missing.compose_project <> '' AND missing.compose_service <> ''
						AND replacement.compose_project = missing.compose_project
						AND replacement.compose_service = missing.compose_service)))`, observedAt); err != nil {
			return fmt.Errorf("retiring replaced expected containers: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE container_inventory_state SET
		reconciled_at = ?, complete = ?, last_error_category = ?, observed_count = ?
		WHERE singleton = 1`, observedAt, boolInteger(batch.Complete),
		batch.LastErrorCategory, len(batch.Instances)); err != nil {
		return fmt.Errorf("updating inventory state: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing container reconciliation: %w", err)
	}
	return nil
}

func upsertContainer(ctx context.Context, tx *sql.Tx, instance model.ContainerInstance, observedAt time.Time) error {
	classification := instance.Classification
	if classification == model.ContainerClassificationUnspecified {
		classification = model.ContainerClassificationUnknown
	}
	inspection := normalizeSafeInspection(instance.Inspection)
	encoded, err := json.Marshal(inspection)
	if err != nil {
		return fmt.Errorf("encoding safe inspection for %q: %w", instance.ID, err)
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO container_instances (
		container_id, name, image, image_id, state, status, compose_project,
		compose_service, service_id, classification, current, present,
		first_seen_at, last_seen_at, absent_at, image_fingerprint,
		configuration_fingerprint, inspection_json, cpu_percent, mem_bytes,
		mem_limit, restarts, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(container_id) DO UPDATE SET
		name = excluded.name, image = excluded.image, image_id = excluded.image_id,
		state = excluded.state, status = excluded.status,
		compose_project = excluded.compose_project, compose_service = excluded.compose_service,
		service_id = excluded.service_id,
		classification = excluded.classification,
		current = 1, present = 1, last_seen_at = excluded.last_seen_at, absent_at = NULL,
		image_fingerprint = excluded.image_fingerprint,
		configuration_fingerprint = excluded.configuration_fingerprint,
		inspection_json = excluded.inspection_json,
		cpu_percent = CASE WHEN excluded.state = 'running' THEN
			COALESCE(excluded.cpu_percent, container_instances.cpu_percent) ELSE NULL END,
		mem_bytes = CASE WHEN excluded.state = 'running' THEN
			COALESCE(excluded.mem_bytes, container_instances.mem_bytes) ELSE NULL END,
		mem_limit = CASE WHEN excluded.state = 'running' THEN
			COALESCE(excluded.mem_limit, container_instances.mem_limit) ELSE NULL END,
		restarts = CASE WHEN excluded.state = 'running' THEN
			COALESCE(excluded.restarts, container_instances.restarts) ELSE NULL END,
		metrics_sampled_at = CASE WHEN excluded.state = 'running'
			AND excluded.cpu_percent IS NULL AND excluded.mem_bytes IS NULL
			AND excluded.mem_limit IS NULL AND excluded.restarts IS NULL
			THEN container_instances.metrics_sampled_at ELSE NULL END,
		updated_at = excluded.updated_at`,
		instance.ID, instance.Name, instance.Image, instance.ImageID, instance.State,
		instance.Status, instance.ComposeProject, instance.ComposeService,
		instance.ServiceID, classification, formatTime(observedAt), formatTime(observedAt),
		instance.ImageFingerprint, instance.ConfigurationFingerprint, string(encoded),
		nullFloat(instance.CPUPercent), nullUint(instance.MemBytes), nullUint(instance.MemLimit),
		nullInteger(instance.Restarts), formatTime(observedAt))
	if err != nil {
		return fmt.Errorf("upserting container %q: %w", instance.ID, err)
	}
	return nil
}

// Get returns one durable container instance by Docker ID.
func (s *ContainerStore) Get(ctx context.Context, id string) (model.ContainerInstance, error) {
	row := s.db.read.QueryRowContext(ctx, "SELECT "+containerColumns+" FROM container_instances WHERE container_id = ?", id)
	instance, err := scanContainer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ContainerInstance{}, fmt.Errorf("%w: %q", ErrContainerNotFound, id)
	}
	if err != nil {
		return model.ContainerInstance{}, err
	}
	return instance, nil
}

// List returns a bounded deterministic inventory slice.
func (s *ContainerStore) List(ctx context.Context, query model.ContainerQuery) ([]model.ContainerInstance, error) {
	statement := "SELECT " + containerColumns + " FROM container_instances WHERE 1 = 1"
	args := []any{}
	if !query.IncludeHistorical {
		statement += " AND current = 1"
	}
	if query.Classification != model.ContainerClassificationUnspecified {
		statement += " AND classification = ?"
		args = append(args, query.Classification)
	}
	if query.State != "" {
		statement += " AND state = ?"
		args = append(args, query.State)
	}
	if query.ServiceID != "" {
		statement += " AND service_id = ?"
		args = append(args, query.ServiceID)
	}

	if query.Project != nil {
		statement += " AND compose_project = ?"

		args = append(args, *query.Project)
	}

	if query.Search != "" {
		statement += ` AND (instr(lower(name), ?) > 0 OR instr(lower(compose_project), ?) > 0
			OR instr(lower(container_id), ?) > 0)`
		needle := strings.ToLower(query.Search)
		args = append(args, needle, needle, needle)
	}

	statement += containerFilter(query.Filter)

	order, err := containerOrder(query.Sort)
	if err != nil {
		return nil, err
	}
	statement += " ORDER BY " + order + " LIMIT ? OFFSET ?" //nolint:gosec // order is selected from containerOrder's fixed allowlist.
	args = append(args, containerLimit(query.Limit), max(query.Offset, 0))

	rows, err := s.db.read.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("listing containers: %w", err)
	}
	defer func() { _ = rows.Close() }()

	instances := []model.ContainerInstance{}
	for rows.Next() {
		instance, err := scanContainer(rows)
		if err != nil {
			return nil, err
		}
		instances = append(instances, instance)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating containers: %w", err)
	}
	return instances, nil
}

// ListAllRunning reads all current running identities in one SQLite snapshot.
func (s *ContainerStore) ListAllRunning(ctx context.Context) ([]model.ContainerInstance, error) {
	rows, err := s.db.read.QueryContext(ctx, "SELECT "+containerColumns+
		" FROM container_instances WHERE current = 1 AND present = 1 AND state = 'running' ORDER BY name, container_id")
	if err != nil {
		return nil, fmt.Errorf("listing running containers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	instances := []model.ContainerInstance{}
	for rows.Next() {
		instance, err := scanContainer(rows)
		if err != nil {
			return nil, err
		}
		instances = append(instances, instance)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating running containers: %w", err)
	}
	return instances, nil
}

// ListAllCurrent returns every current identity in one SQLite snapshot for
// classification finding evaluation, including absent expected containers.
func (s *ContainerStore) ListAllCurrent(ctx context.Context) ([]model.ContainerInstance, error) {
	rows, err := s.db.read.QueryContext(ctx, "SELECT "+containerColumns+
		" FROM container_instances WHERE current = 1 ORDER BY name, container_id")
	if err != nil {
		return nil, fmt.Errorf("listing current containers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	instances := []model.ContainerInstance{}
	for rows.Next() {
		instance, err := scanContainer(rows)
		if err != nil {
			return nil, err
		}
		instances = append(instances, instance)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating current containers: %w", err)
	}
	return instances, nil
}

// ListClassificationCandidates includes current rows plus retired identities
// with active inventory findings so replacement can emit a negative recovery.
func (s *ContainerStore) ListClassificationCandidates(ctx context.Context) ([]model.ContainerInstance, error) {
	rows, err := s.db.read.QueryContext(ctx, "SELECT "+containerColumns+` FROM container_instances
		WHERE current = 1 OR container_id IN (
			SELECT DISTINCT container_id FROM security_findings
			WHERE status IN ('open','acknowledged','suppressed')
			AND rule_id IN ('inventory.unknown_container','inventory.missing_expected')
		) ORDER BY name, container_id`)
	if err != nil {
		return nil, fmt.Errorf("listing classification candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	instances := []model.ContainerInstance{}
	for rows.Next() {
		instance, err := scanContainer(rows)
		if err != nil {
			return nil, err
		}
		instances = append(instances, instance)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating classification candidates: %w", err)
	}
	return instances, nil
}

// ProjectCoverage counts all current identities before list filters and pagination.
// The empty Compose label is a distinct group. Do not load inspection payloads.
func (s *ContainerStore) ProjectCoverage(ctx context.Context, since, now time.Time) ([]model.ProjectCoverage, error) {
	const query = `WITH coverage AS (
		SELECT compose_project, present, classification,
			CASE
				WHEN present = 0 THEN 'absent'
				WHEN state <> 'running' THEN 'stopped'
				WHEN cpu_percent IS NULL OR mem_bytes IS NULL OR julianday(metrics_sampled_at) IS NULL
					OR julianday(metrics_sampled_at) > julianday(?) THEN 'missing'
				WHEN julianday(metrics_sampled_at) < julianday(?) THEN 'stale'
				ELSE 'recent'
			END AS sample
		FROM container_instances WHERE current = 1
	)
	SELECT compose_project, sum(sample = 'recent'), sum(sample = 'stale'), sum(sample = 'missing'),
		sum(sample = 'stopped'), sum(sample = 'absent'), sum(present = 1 AND classification = 'managed')
	FROM coverage GROUP BY compose_project ORDER BY compose_project = '', compose_project`

	rows, err := s.db.read.QueryContext(ctx, query, formatTime(now), formatTime(since))
	if err != nil {
		return nil, fmt.Errorf("loading project coverage: %w", err)
	}

	defer func() { _ = rows.Close() }()

	projects := []model.ProjectCoverage{}

	for rows.Next() {
		var p model.ProjectCoverage
		if err := rows.Scan(&p.Project, &p.Recent, &p.Stale, &p.Missing, &p.Stopped, &p.Absent, &p.Managed); err != nil {
			return nil, fmt.Errorf("scanning project coverage: %w", err)
		}

		projects = append(projects, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating project coverage: %w", err)
	}

	return projects, nil
}

// Summary returns collector freshness and current/present totals.
func (s *ContainerStore) Summary(ctx context.Context) (model.InventorySummary, error) {
	var (
		summary      model.InventorySummary
		reconciledAt sql.NullString
		complete     int
	)

	err := s.db.read.QueryRowContext(ctx, `SELECT reconciled_at, complete,
		last_error_category, observed_count,
		(SELECT COUNT(*) FROM container_instances WHERE current = 1),
		(SELECT COUNT(*) FROM container_instances WHERE current = 1 AND present = 1)
		FROM container_inventory_state WHERE singleton = 1`).Scan(
		&reconciledAt, &complete, &summary.LastErrorCategory, &summary.ObservedCount,
		&summary.CurrentCount, &summary.PresentCount)
	if err != nil {
		return model.InventorySummary{}, fmt.Errorf("querying inventory summary: %w", err)
	}
	summary.ReconciledAt, err = parseNullTime(reconciledAt, "reconciled_at")
	if err != nil {
		return model.InventorySummary{}, err
	}
	summary.Complete = complete != 0
	return summary, nil
}

// PostureSummary returns inventory freshness and counts in one snapshot.
func (s *ContainerStore) PostureSummary(ctx context.Context) (model.InventorySummary, model.InventoryPosture, error) {
	var (
		freshness    model.InventorySummary
		posture      model.InventoryPosture
		reconciledAt sql.NullString
		complete     int
	)

	err := s.db.read.QueryRowContext(ctx, `WITH critical AS (
		SELECT DISTINCT container_id FROM security_findings
		WHERE severity = 'critical' AND status IN ('open', 'acknowledged')
	), posture AS (
		SELECT COUNT(*) AS total, COUNT(critical.container_id) AS critical,
			COUNT(CASE WHEN i.classification = 'unknown' THEN 1 END) AS unknown,
			COUNT(CASE WHEN i.state <> 'running' THEN 1 END) AS stopped
		FROM container_instances i LEFT JOIN critical ON critical.container_id = i.container_id
		WHERE i.current = 1
	)
	SELECT reconciled_at, complete, last_error_category, observed_count,
		posture.total, posture.critical, posture.unknown, posture.stopped
	FROM container_inventory_state CROSS JOIN posture WHERE singleton = 1`).Scan(
		&reconciledAt, &complete, &freshness.LastErrorCategory, &freshness.ObservedCount,
		&posture.Total, &posture.Critical, &posture.Unknown, &posture.Stopped,
	)
	if err != nil {
		return model.InventorySummary{}, model.InventoryPosture{}, fmt.Errorf("querying inventory posture: %w", err)
	}

	freshness.ReconciledAt, err = parseNullTime(reconciledAt, "reconciled_at")
	if err != nil {
		return model.InventorySummary{}, model.InventoryPosture{}, err
	}

	freshness.Complete = complete != 0

	return freshness, posture, nil
}

type containerScanner interface {
	Scan(dest ...any) error
}

func scanContainer(scanner containerScanner) (model.ContainerInstance, error) {
	var (
		instance                     model.ContainerInstance
		classification               string
		current, present             int
		firstSeen, lastSeen          string
		absentAt, sampledAt          sql.NullString
		inspectionJSON               string
		cpuPercent                   sql.NullFloat64
		memBytes, memLimit, restarts sql.NullInt64
	)
	if err := scanner.Scan(&instance.ID, &instance.Name, &instance.Image, &instance.ImageID,
		&instance.State, &instance.Status, &instance.ComposeProject, &instance.ComposeService,
		&instance.ServiceID, &classification, &current, &present, &firstSeen, &lastSeen,
		&absentAt, &instance.ImageFingerprint, &instance.ConfigurationFingerprint,
		&inspectionJSON, &cpuPercent, &memBytes, &memLimit, &restarts, &sampledAt); err != nil {
		return model.ContainerInstance{}, err
	}
	var err error
	instance.FirstSeenAt, err = parseTime(firstSeen, "first_seen_at")
	if err != nil {
		return model.ContainerInstance{}, err
	}
	instance.LastSeenAt, err = parseTime(lastSeen, "last_seen_at")
	if err != nil {
		return model.ContainerInstance{}, err
	}
	instance.AbsentAt, err = parseNullTime(absentAt, "absent_at")
	if err != nil {
		return model.ContainerInstance{}, err
	}

	instance.SampledAt, err = parseNullTime(sampledAt, "metrics_sampled_at")
	if err != nil {
		return model.ContainerInstance{}, err
	}
	if err := json.Unmarshal([]byte(inspectionJSON), &instance.Inspection); err != nil {
		return model.ContainerInstance{}, fmt.Errorf("decoding safe inspection for %q: %w", instance.ID, err)
	}
	instance.Inspection = normalizeSafeInspection(instance.Inspection)
	instance.Classification = model.ContainerClassification(classification)
	instance.Current = current != 0
	instance.Present = present != 0
	if cpuPercent.Valid {
		instance.CPUPercent = &cpuPercent.Float64
	}
	if memBytes.Valid && memBytes.Int64 >= 0 {
		value := uint64(memBytes.Int64) //nolint:gosec // non-negative SQL value is checked immediately above.
		instance.MemBytes = &value
	}
	if memLimit.Valid && memLimit.Int64 >= 0 {
		value := uint64(memLimit.Int64) //nolint:gosec // non-negative SQL value is checked immediately above.
		instance.MemLimit = &value
	}
	if restarts.Valid {
		value := int(restarts.Int64)
		instance.Restarts = &value
	}
	return instance, nil
}

func validateInventoryBatch(batch model.InventoryBatch) error {
	seen := make(map[string]struct{}, len(batch.Instances))
	for _, instance := range batch.Instances {
		if strings.TrimSpace(instance.ID) == "" || strings.TrimSpace(instance.Name) == "" {
			return errors.New("reconciling containers: id and name are required")
		}
		if len(instance.ID) > 128 || len(instance.Name) > 256 {
			return errors.New("reconciling containers: bounded identity is too long")
		}
		if _, ok := seen[instance.ID]; ok {
			return fmt.Errorf("reconciling containers: duplicate id %q", instance.ID)
		}
		seen[instance.ID] = struct{}{}
	}
	return nil
}

func normalizeSafeInspection(value model.SafeInspection) model.SafeInspection {
	if value.CapAdd == nil {
		value.CapAdd = []string{}
	}
	if value.Mounts == nil {
		value.Mounts = []model.SafeMount{}
	}
	return value
}

func containerOrder(sort string) (string, error) {
	switch sort {
	case "", "name":
		return "name ASC, container_id ASC", nil
	case "last_seen":
		return "last_seen_at DESC, container_id ASC", nil
	case "state":
		return "state ASC, name ASC, container_id ASC", nil
	case "cpu":
		return "cpu_percent DESC, name ASC, container_id ASC", nil
	case "project":
		return "compose_project = '' ASC, compose_project ASC, name ASC, container_id ASC", nil
	default:
		return "", fmt.Errorf("unknown container sort %q", sort)
	}
}

func containerFilter(filter string) string {
	switch filter {
	case "running":
		return " AND present = 1 AND state = 'running'"
	case "stopped":
		return " AND present = 1 AND state <> 'running'"
	case "unknown":
		return " AND classification = 'unknown'"
	case "risky":
		return ` AND container_id IN (SELECT container_id FROM security_findings
			WHERE status IN ('open', 'acknowledged'))`
	default:
		return ""
	}
}

func containerLimit(limit int) int {
	if limit <= 0 || limit > 500 {
		return 100
	}
	return limit
}

func nullUint(value *uint64) any {
	if value == nil {
		return nil
	}
	if *value > math.MaxInt64 {
		return int64(math.MaxInt64)
	}
	return int64(*value) //nolint:gosec // the MaxInt64 bound is checked immediately above.
}

func nullInteger(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}
