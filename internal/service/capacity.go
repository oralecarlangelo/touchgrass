package service

import (
	"context"
	"sync"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const (
	capacityGiB     = 1 << 30
	capacityWindow  = 7 * 24 * time.Hour
	capacityHealthy = "ok"
	capacityWarning = "warning"
	capacityBlocked = "blocked"
	capacityUnknown = "unknown"
)

type capacityCache struct {
	mu        sync.RWMutex
	restore   sync.Once
	forecast  model.CapacityForecast
	lastAlert string
}

// DeploymentFloor returns the minimum free space to retain for local builds.
func DeploymentFloor(totalBytes int64) int64 {
	return max(15*capacityGiB, totalBytes/10)
}

// CapacityForecast returns the in-memory host series without consulting Docker
// or SQLite. Preserve the chart but suppress predictions when sampling stalls.
func (s *Sampler) CapacityForecast() model.CapacityForecast {
	s.capacity.mu.RLock()
	defer s.capacity.mu.RUnlock()

	f := s.capacity.forecast

	f.History = append([]model.CapacityPoint{}, f.History...)
	if f.SampledAt == nil || time.Since(*f.SampledAt) > max(5*time.Minute, 2*s.interval) || f.SampledAt.After(time.Now()) {
		unknownCapacity(&f)
	}

	return f
}

func unknownCapacity(f *model.CapacityForecast) {
	f.Status = capacityUnknown
	f.Stale = true
	f.GrowthBytesPerDay = nil
	f.HoursToFloor = nil
}

func (s *Sampler) observeCapacity(ctx context.Context, sample model.HostSample) {
	c := &s.capacity
	c.restore.Do(func() {
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()

		history, err := s.fleet.CapacityHistory(readCtx, sample.SampledAt)
		if err != nil {
			s.logger.Warn("disk history unavailable, starting with live observations", "error", err)
			return
		}

		c.mu.Lock()
		defer c.mu.Unlock()

		for _, row := range history {
			recordCapacity(&c.forecast, row)
		}
	})

	c.mu.Lock()
	recordCapacity(&c.forecast, sample)
	status := c.forecast.Status
	alert := c.shouldAlert(status)
	c.mu.Unlock()

	if !alert || s.notifications == nil {
		return
	}

	_, err := s.notifications.Insert(
		ctx,
		"",
		model.NotificationAlertBreach,
		"Host disk capacity · "+status,
		"Review free space and the deployment limit in Operations → Storage.",
	)
	if err != nil {
		c.mu.Lock()
		if c.lastAlert == status {
			c.lastAlert = ""
		}
		c.mu.Unlock()
		s.logger.Warn("disk capacity notification failed", "error", err)
	}
}

// shouldAlert emits once per pressure episode and again on escalation.
// Stale samples and a downgrade from blocked to warning do not rearm it.
func (c *capacityCache) shouldAlert(status string) bool {
	if status == capacityHealthy {
		c.lastAlert = ""
		return false
	}

	if status == capacityUnknown || status == c.lastAlert || c.lastAlert == capacityBlocked {
		return false
	}

	c.lastAlert = status

	return true
}

func recordCapacity(f *model.CapacityForecast, sample model.HostSample) {
	if sample.DiskTotal == nil || sample.DiskUsed == nil || sample.SampledAt.IsZero() {
		unknownCapacity(f)
		return
	}

	total, used := *sample.DiskTotal, *sample.DiskUsed
	if total <= 0 || used < 0 || used > total {
		unknownCapacity(f)
		return
	}

	at := sample.SampledAt.UTC()
	free := total - used
	floor := DeploymentFloor(total)
	// Divide before multiplying to avoid overflow on large devices.
	warning := max(22*capacityGiB, total/100*12+total%100*12/100)
	f.History = capacityHistory(*f, model.CapacityPoint{SampledAt: at, FreeBytes: free}, total)
	f.SampledAt = &at
	f.FreeBytes = &free
	f.TotalBytes = &total
	f.FloorBytes = &floor
	f.WarningBytes = &warning
	f.Stale = false
	f.GrowthBytesPerDay, f.HoursToFloor = capacityTrend(f.History, floor)

	switch {
	case free < floor:
		f.Status = capacityBlocked
	case free < warning, f.HoursToFloor != nil && *f.HoursToFloor <= 72:
		f.Status = capacityWarning
	default:
		f.Status = capacityHealthy
	}
}

func capacityHistory(f model.CapacityForecast, point model.CapacityPoint, total int64) []model.CapacityPoint {
	if f.SampledAt == nil || f.TotalBytes == nil || total != *f.TotalBytes {
		return []model.CapacityPoint{point}
	}

	gap := point.SampledAt.Sub(*f.SampledAt)
	if gap < 0 || gap > 26*time.Hour {
		return []model.CapacityPoint{point}
	}

	history := f.History
	for len(history) > 0 && point.SampledAt.Sub(history[0].SampledAt) > capacityWindow {
		history = history[1:]
	}

	if len(history) > 0 && point.SampledAt.Truncate(time.Hour).Equal(f.SampledAt.Truncate(time.Hour)) {
		history = history[:len(history)-1]
	}

	return append(history, point)
}

func capacityTrend(history []model.CapacityPoint, floor int64) (*float64, *float64) {
	if len(history) < 3 {
		return nil, nil
	}

	first, last := history[0], history[len(history)-1]

	hours := last.SampledAt.Sub(first.SampledAt).Hours()
	if hours < 24 {
		return nil, nil
	}

	growth := float64(first.FreeBytes-last.FreeBytes) * 24 / hours
	if growth <= 0 || last.FreeBytes < floor {
		return &growth, nil
	}

	remaining := float64(last.FreeBytes-floor) * 24 / growth

	return &growth, &remaining
}
