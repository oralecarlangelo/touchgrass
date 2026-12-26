package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ensureUsage measures rows inherited from before migration 0035 once, outside
// the write transaction. Subtracting the trigger deltas in the same snapshot
// isolates the original contribution, even if old rows have since disappeared.
func (s *MaintenanceStore) ensureUsage(ctx context.Context) error {
	const measure = `SELECT
		COALESCE((SELECT SUM(length(line)+length(container)+length(stream)+length(service_id)+length(ts))
			FROM log_lines), 0) +
		COALESCE((SELECT SUM(length(message)+length(attributes)+length(service_id)+length(ts))
			FROM sdk_logs), 0) - log_bytes,
		(SELECT COUNT(*) FROM container_events) - event_rows
		FROM maintenance_usage WHERE ready = 0`

	var logs, events int64

	err := s.db.read.QueryRowContext(ctx, measure).Scan(&logs, &events)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("measuring initial maintenance usage: %w", err)
	}

	// Add to the latest deltas, including any commits after the read. A
	// competing sweep that already applied the baseline wins exactly once.
	const apply = `UPDATE maintenance_usage
		SET log_bytes = log_bytes + ?, event_rows = event_rows + ?, ready = 1
		WHERE ready = 0`
	if _, err := s.db.sql.ExecContext(ctx, apply, logs, events); err != nil {
		return fmt.Errorf("initializing maintenance usage: %w", err)
	}

	return nil
}
