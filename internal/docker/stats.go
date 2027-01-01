package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/docker/docker/api/types/container"
)

// Stats is one container's resource snapshot.
type Stats struct {
	CPUPercent float64
	MemBytes   uint64
	MemLimit   uint64
	DiskBytes  int64
	Restarts   int
	StartedAt  time.Time
}

// Stats collects a one-shot resource snapshot for id.
func (c *Client) Stats(ctx context.Context, id string, includeDisk bool) (Stats, error) {
	return guardedCall(ctx, c.guard, defaultDockerCallTimeout,
		func(callCtx context.Context) (Stats, error) {
			stats, err := c.statsJSON(callCtx, id)
			if err != nil {
				return Stats{}, err
			}

			// Only managed services consume writable-layer bytes. Request them
			// on the already bounded inspect, never a daemon-wide sized list.
			info, _, err := c.cli.ContainerInspectWithRaw(callCtx, id, includeDisk)
			if err != nil {
				return Stats{}, fmt.Errorf("inspecting container %s: %w", shortID(id), err)
			}

			if info.ContainerJSONBase == nil || (includeDisk && info.SizeRw == nil) {
				return Stats{}, fmt.Errorf("incomplete inspection for container %s", shortID(id))
			}

			var disk int64
			if includeDisk {
				disk = *info.SizeRw
			}

			return Stats{
				DiskBytes:  disk,
				CPUPercent: cpuPercent(stats),
				MemBytes:   memUsage(stats),
				MemLimit:   stats.MemoryStats.Limit,
				Restarts:   info.RestartCount,
				StartedAt:  startedAt(info),
			}, nil
		})
}

// statsSample projects only the counters used by the sampler. In particular,
// avoid allocating maps for every network interface and cgroup memory counter.
type statsSample struct {
	CPUStats    container.CPUStats `json:"cpu_stats"`
	PreCPUStats container.CPUStats `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64 `json:"usage"`
		Limit uint64 `json:"limit"`
		Stats struct {
			InactiveFile      uint64 `json:"inactive_file"`
			TotalInactiveFile uint64 `json:"total_inactive_file"`
		} `json:"stats"`
	} `json:"memory_stats"`
}

// statsJSON fetches one stats snapshot without streaming.
func (c *Client) statsJSON(ctx context.Context, id string) (statsSample, error) {
	resp, err := c.cli.ContainerStats(ctx, id, false)
	if err != nil {
		return statsSample{}, fmt.Errorf("reading stats for %s: %w", shortID(id), err)
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	var stats statsSample

	if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
		return statsSample{}, fmt.Errorf("decoding stats for %s: %w", shortID(id), err)
	}

	return stats, nil
}

// cpuPercent replicates docker stats CPU% from one snapshot with its predecessor.
func cpuPercent(stats statsSample) float64 {
	cpuDelta := float64(stats.CPUStats.CPUUsage.TotalUsage - stats.PreCPUStats.CPUUsage.TotalUsage)
	systemDelta := float64(stats.CPUStats.SystemUsage - stats.PreCPUStats.SystemUsage)

	if cpuDelta <= 0 || systemDelta <= 0 {
		return 0
	}

	cpus := float64(stats.CPUStats.OnlineCPUs)
	if cpus <= 0 {
		cpus = float64(len(stats.CPUStats.CPUUsage.PercpuUsage))
	}

	if cpus <= 0 {
		cpus = 1
	}

	return cpuDelta / systemDelta * cpus * 100
}

// memUsage replicates docker stats MEM USAGE: raw usage minus inactive
// file cache (cgroup v2 `inactive_file`, cgroup v1
// `total_inactive_file`), clamped at zero.
func memUsage(stats statsSample) uint64 {
	usage := stats.MemoryStats.Usage
	cache := stats.MemoryStats.Stats.InactiveFile

	if cache == 0 {
		cache = stats.MemoryStats.Stats.TotalInactiveFile
	}

	if cache >= usage {
		return 0
	}

	return usage - cache
}

// startedAt parses the container start time, tolerating garbage.
func startedAt(info container.InspectResponse) time.Time {
	if info.ContainerJSONBase == nil || info.State == nil {
		return time.Time{}
	}

	started, err := time.Parse(time.RFC3339, info.State.StartedAt)
	if err != nil {
		return time.Time{}
	}

	return started
}

// shortID truncates identifiers for errors.
func shortID(id string) string {
	const maxLen = 12

	if len(id) > maxLen {
		return id[:maxLen]
	}

	return id
}
