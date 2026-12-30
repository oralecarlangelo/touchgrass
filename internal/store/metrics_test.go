package store

import (
	"context"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// testContainerBlue is a stubbed container name.
const testContainerBlue = "api-blue-1"

func TestMetricInsertList(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	ctx := context.Background()
	metrics := NewMetricStore(db)

	now := time.Now().Truncate(time.Second)

	old := model.Metric{
		ServiceID: testServiceAPI, ContainerName: testContainerBlue, SampledAt: now.Add(-time.Hour),
		CPUPercent: 10, MemBytes: 100, MemLimit: 1000, DiskBytes: 50, Restarts: 0, UptimeSecs: 100,
	}
	fresh := model.Metric{
		ServiceID: testServiceAPI, ContainerName: testContainerBlue, SampledAt: now,
		CPUPercent: 20, MemBytes: 200, MemLimit: 1000, DiskBytes: 60, Restarts: 1, UptimeSecs: 200,
	}

	if err := metrics.Insert(ctx, old); err != nil {
		t.Fatalf("Insert() error = %v, want nil", err)
	}

	if err := metrics.Insert(ctx, fresh); err != nil {
		t.Fatalf("Insert() error = %v, want nil", err)
	}

	got, err := metrics.ListByService(ctx, testServiceAPI, time.Time{}, 100)
	if err != nil {
		t.Fatalf("ListByService() error = %v, want nil", err)
	}

	if len(got) != 2 || got[0].CPUPercent != 10 || got[1].CPUPercent != 20 {
		t.Fatalf("ListByService() = %+v, want chronological pair", got)
	}

	since, err := metrics.ListByService(ctx, testServiceAPI, now, 100)
	if err != nil {
		t.Fatalf("ListByService() error = %v, want nil", err)
	}

	if len(since) != 1 || since[0].CPUPercent != 20 {
		t.Errorf("ListByService(since) = %+v, want fresh sample only", since)
	}
}

func TestMetricTrim(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	ctx := context.Background()
	metrics := NewMetricStore(db)

	now := time.Now().Truncate(time.Second)

	if err := metrics.Insert(ctx, model.Metric{
		ServiceID: testServiceAPI, ContainerName: testContainerBlue, SampledAt: now.Add(-time.Hour),
	}); err != nil {
		t.Fatalf("Insert() error = %v, want nil", err)
	}

	if err := metrics.Insert(ctx, model.Metric{
		ServiceID: testServiceAPI, ContainerName: testContainerBlue, SampledAt: now,
	}); err != nil {
		t.Fatalf("Insert() error = %v, want nil", err)
	}

	trimmed, err := metrics.TrimBefore(ctx, now)
	if err != nil {
		t.Fatalf("TrimBefore() error = %v, want nil", err)
	}

	if trimmed != 1 {
		t.Errorf("TrimBefore() = %d, want 1", trimmed)
	}

	remaining, err := metrics.ListByService(ctx, testServiceAPI, time.Time{}, 100)
	if err != nil {
		t.Fatalf("ListByService() error = %v, want nil", err)
	}

	if len(remaining) != 1 {
		t.Errorf("remaining samples = %d, want 1", len(remaining))
	}
}

func TestMetricLimitKeepsNewestWindow(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	metrics := NewMetricStore(db)
	now := time.Now().UTC().Truncate(time.Second)
	// An out-of-order insert and two samples from the same collection cycle.
	batch := []model.Metric{
		{ServiceID: testServiceAPI, ContainerName: "demo-a", SampledAt: now, CPUPercent: 10},
		{ServiceID: testServiceAPI, ContainerName: "demo-b", SampledAt: now, CPUPercent: 15},
		{ServiceID: testServiceAPI, ContainerName: "demo-a", SampledAt: now.Add(-time.Hour), CPUPercent: 1},
	}
	if err := metrics.InsertBatch(t.Context(), batch); err != nil {
		t.Fatal(err)
	}

	got, err := metrics.ListByService(t.Context(), testServiceAPI, now.Add(-2*time.Hour), 2)
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 2 || got[0].CPUPercent != 10 || got[1].CPUPercent != 15 {
		t.Fatalf("latest pair in cycle order = %+v", got)
	}
}

func TestMetricWindowIncludesFractionalStart(t *testing.T) {
	t.Parallel()
	metrics := NewMetricStore(openTestDB(t))
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

	sample := model.Metric{
		ServiceID: testServiceAPI, ContainerName: "demo",
		SampledAt: start.Add(180 * time.Millisecond),
	}
	if err := metrics.Insert(t.Context(), sample); err != nil {
		t.Fatal(err)
	}

	for _, delta := range []time.Duration{0, 100 * time.Millisecond, 180 * time.Millisecond, 181 * time.Millisecond} {
		since := start.Add(delta)

		got, err := metrics.ListByService(t.Context(), testServiceAPI, since, 1)
		if err != nil {
			t.Fatal(err)
		}

		if (len(got) == 1) != !sample.SampledAt.Before(since) {
			t.Fatalf("start offset %v returned %d samples", delta, len(got))
		}
	}
}
