package service

import (
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func capacitySample(at time.Time, total, free int64) model.HostSample {
	used := total - free
	return model.HostSample{SampledAt: at, DiskUsed: &used, DiskTotal: &total}
}

func TestCapacityThresholds(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                        string
		total, free, floor, warning int64
		status                      string
	}{
		{name: "absolute blocked", total: 80, free: 15*capacityGiB - 1, floor: 15, warning: 22, status: capacityBlocked},
		{name: "absolute floor", total: 80, free: 15 * capacityGiB, floor: 15, warning: 22, status: capacityWarning},
		{name: "absolute warning", total: 80, free: 22 * capacityGiB, floor: 15, warning: 22, status: capacityHealthy},
		{name: "relative blocked", total: 200, free: 20*capacityGiB - 1, floor: 20, warning: 24, status: capacityBlocked},
		{name: "relative warning", total: 200, free: 24*capacityGiB - 1, floor: 20, warning: 24, status: capacityWarning},
		{name: "relative healthy", total: 200, free: 24 * capacityGiB, floor: 20, warning: 24, status: capacityHealthy},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var f model.CapacityForecast
			recordCapacity(&f, capacitySample(time.Now(), tt.total*capacityGiB, tt.free))

			if f.Status != tt.status || *f.FloorBytes != tt.floor*capacityGiB || *f.WarningBytes != tt.warning*capacityGiB {
				t.Fatalf("unexpected capacity %+v", f)
			}

			if f.GrowthBytesPerDay != nil || f.HoursToFloor != nil {
				t.Fatal("cold forecast presented as ready")
			}
		})
	}
}

func TestCapacityHistory(t *testing.T) {
	t.Parallel()

	var f model.CapacityForecast

	now := time.Now().UTC().Truncate(time.Hour)
	add := func(delta time.Duration, free int64) {
		recordCapacity(&f, capacitySample(now.Add(delta), 100*capacityGiB, free*capacityGiB))
	}
	add(-24*time.Hour, 35)
	add(-12*time.Hour, 31)
	add(-time.Hour, 30)

	if f.GrowthBytesPerDay != nil {
		t.Fatal("forecast before 24 hours")
	}

	add(0, 30)

	if f.Status != capacityWarning || *f.HoursToFloor != 72 || *f.GrowthBytesPerDay != 5*capacityGiB {
		t.Fatalf("forecast %+v", f)
	}

	add(5*time.Minute, 45)

	if len(f.History) != 4 || *f.GrowthBytesPerDay >= 0 || f.HoursToFloor != nil || f.Status != capacityHealthy {
		t.Fatalf("recovery %+v", f)
	}

	add(28*time.Hour, 25)

	if len(f.History) != 1 || f.GrowthBytesPerDay != nil {
		t.Fatal("bridged outage")
	}

	add(29*time.Hour, 24)
	recordCapacity(&f, capacitySample(now.Add(30*time.Hour), 120*capacityGiB, 32*capacityGiB))

	if len(f.History) != 1 || f.GrowthBytesPerDay != nil {
		t.Fatal("bridged filesystem resize")
	}
}

func TestCapacityStale(t *testing.T) {
	t.Parallel()

	var s Sampler
	if got := s.CapacityForecast(); got.Status != capacityUnknown || !got.Stale || got.History == nil {
		t.Fatalf("cold snapshot %+v", got)
	}

	now := time.Now().UTC()
	recordCapacity(&s.capacity.forecast, capacitySample(now.Add(-time.Hour), 100*capacityGiB, 30*capacityGiB))

	if got := s.CapacityForecast(); got.Status != capacityUnknown || !got.Stale || len(got.History) != 1 {
		t.Fatalf("stale snapshot %+v", got)
	}

	recordCapacity(&s.capacity.forecast, capacitySample(now, 100*capacityGiB, 22*capacityGiB))
	got := s.CapacityForecast()

	got.History[0].FreeBytes = 0
	if got.Stale || got.Status != capacityHealthy || s.CapacityForecast().History[0].FreeBytes == 0 {
		t.Fatalf("aliased snapshot %+v", got)
	}

	recordCapacity(&s.capacity.forecast, model.HostSample{SampledAt: now})

	if got := s.CapacityForecast(); !got.Stale || got.Status != capacityUnknown || *got.FreeBytes != 22*capacityGiB {
		t.Fatalf("failed snapshot %+v", got)
	}
}

func TestCapacityHistoryBound(t *testing.T) {
	t.Parallel()

	var f model.CapacityForecast

	now := time.Now().UTC()
	for i := range 200 {
		recordCapacity(&f, capacitySample(now.Add(time.Duration(i)*time.Hour), 100*capacityGiB, 32*capacityGiB))
	}

	if len(f.History) > 169 || len(f.History) < 168 || *f.GrowthBytesPerDay != 0 || f.HoursToFloor != nil {
		t.Fatalf("invalid history len %d", len(f.History))
	}
}
