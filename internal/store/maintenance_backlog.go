package store

import (
	"context"
	"fmt"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// Both log sources share one budget. Merge their timestamp indexes so pressure
// from one source cannot empty the other source's more recent records.
const oldestLogs = `
 SELECT id, ts, 'log_lines', length(line)+length(container)+length(stream)+length(service_id)+length(ts)
 FROM log_lines
 UNION ALL
 SELECT id, ts, 'sdk_logs', length(message)+length(attributes)+length(service_id)+length(ts)
 FROM sdk_logs
 ORDER BY ts, id LIMIT ?`

type chargedLog struct {
	id     int64
	table  string
	charge int64
}

func scanChargedLog(row scanner) (chargedLog, error) {
	var entry chargedLog

	var stamp string
	if err := row.Scan(&entry.id, &stamp, &entry.table, &entry.charge); err != nil {
		return chargedLog{}, fmt.Errorf("scanning oldest log: %w", err)
	}

	return entry, nil
}

// trimLogBudget stops at the budget, the catch-up limit or an empty queue.
// Recheck the transactionally maintained charge between batches because the
// collector may also be trimming rows to its per-service cap.
func (s *MaintenanceStore) trimLogBudget(
	ctx context.Context,
	policy model.MaintenancePolicy,
	result *model.MaintenanceResult,
) error {
	for range policy.CatchUpBatches {
		var usage int64
		if err := s.db.read.QueryRowContext(ctx, "SELECT log_bytes FROM maintenance_usage WHERE ready=1").Scan(&usage); err != nil {
			return fmt.Errorf("reading log usage: %w", err)
		}

		if usage <= policy.LogMaxBytes {
			return nil
		}

		rows, err := queryRows(ctx, s.db.read, rowQuery[chargedLog]{
			what: "oldest logs", query: oldestLogs, args: []any{policy.BatchSize}, scan: scanChargedLog,
		})
		if err != nil {
			return err
		}

		keys := map[string][]int64{}
		for _, row := range rows {
			keys[row.table] = append(keys[row.table], row.id)

			usage -= row.charge
			if usage <= policy.LogMaxBytes {
				break
			}
		}

		for _, table := range []string{tableLogLines, tableSDKLogs} {
			if len(keys[table]) == 0 {
				continue
			}

			deleted, err := s.deleteKeys(ctx, retentionTarget{table: table}, keys[table], "")
			if err != nil {
				return err
			}

			result.DeletedByTable[table] += deleted
			result.DeletedRows += deleted
		}

		if len(rows) < policy.BatchSize {
			return nil
		}
	}

	return nil
}
