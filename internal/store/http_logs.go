package store

import (
	"context"
	"slices"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// TimingLines walks the service/id index. On first use, read only the latest
// batch, then follow inserts in order even if event timestamps arrive late.
func (s *LogStore) TimingLines(ctx context.Context, serviceID string, offset int64) ([]model.LogLine, error) {
	query := rowQuery[model.LogLine]{
		what: "service timing lines",
		query: `SELECT id, service_id, container, stream, line, ts, created_at
			FROM log_lines WHERE service_id=? AND id>? ORDER BY id ASC LIMIT 1000`,
		args: []any{serviceID, offset}, scan: scanLogLine,
	}
	if offset == 0 {
		query.query = `SELECT id, service_id, container, stream, line, ts, created_at
			FROM log_lines WHERE service_id=? ORDER BY id DESC LIMIT 1000`
		query.args = []any{serviceID}
	}

	lines, err := queryRows(ctx, s.db.read, query)
	if offset == 0 {
		slices.Reverse(lines)
	}

	return lines, err
}
