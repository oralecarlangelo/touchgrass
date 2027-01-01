package store

import (
	"context"
	"fmt"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// CapacityHistory restores the last valid reading in each UTC hour of the
// previous week. The normal sampler writes these rows and owns their expiry.
func (s *FleetStore) CapacityHistory(ctx context.Context, now time.Time) ([]model.HostSample, error) {
	const query = `SELECT sampled_at, disk_used, disk_total
		FROM host_samples WHERE id IN (
			SELECT MAX(id) FROM host_samples
			WHERE sampled_at >= ? AND sampled_at <= ? AND disk_total > 0
				AND disk_used BETWEEN 0 AND disk_total
			GROUP BY substr(sampled_at, 1, 13)
			ORDER BY substr(sampled_at, 1, 13) DESC LIMIT 169
		) ORDER BY sampled_at`

	return queryRows(ctx, s.db.read, rowQuery[model.HostSample]{
		what: "host disk history", query: query,
		args: []any{formatTime(now.Add(-7 * 24 * time.Hour)), formatTime(now)},
		scan: scanCapacitySample,
	})
}

func scanCapacitySample(row scanner) (model.HostSample, error) {
	var (
		raw         string
		used, total int64
	)
	if err := row.Scan(&raw, &used, &total); err != nil {
		return model.HostSample{}, fmt.Errorf("scanning host disk history: %w", err)
	}

	at, err := parseTime(raw, "sampled_at")
	if err != nil {
		return model.HostSample{}, err
	}

	return model.HostSample{SampledAt: at, DiskUsed: &used, DiskTotal: &total}, nil
}
