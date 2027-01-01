//go:build integration

package service

import (
	"errors"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestCapacityStartupAndNotifications(t *testing.T) {
	t.Parallel()
	s, _ := testSampler(t, stubStatsLister{})
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)

	const total = 100 * capacityGiB
	for _, sample := range []model.HostSample{
		capacitySample(now.Add(-170*time.Hour), total, 90*capacityGiB),
		capacitySample(now.Add(-25*time.Hour), total, 40*capacityGiB),
		capacitySample(now.Add(-25*time.Hour+time.Minute), total, 35*capacityGiB),
		capacitySample(now.Add(-12*time.Hour), total, 33*capacityGiB),
		{SampledAt: now.Add(-8 * time.Hour)},
		capacitySample(now.Add(6*time.Hour), total, 12*capacityGiB),
	} {
		if err := s.fleet.InsertHost(ctx, sample); err != nil {
			t.Fatal(err)
		}
	}

	s.observeCapacity(ctx, capacitySample(now, total, 29*capacityGiB))

	got := s.capacity.forecast
	if len(got.History) != 3 || got.History[0].FreeBytes != 35*capacityGiB ||
		got.Status != capacityWarning || got.HoursToFloor == nil {
		t.Fatalf("invalid restored forecast %+v", got)
	}

	for i, free := range []int64{21, 21, 14, 14, 20, 40, 21} {
		s.observeCapacity(ctx, capacitySample(now.Add(time.Duration(i+1)*time.Minute), total, free*capacityGiB))
	}

	notices, err := s.notifications.List(ctx, "", 20)
	if err != nil {
		t.Fatal(err)
	}

	if len(notices) != 3 || notices[1].ServiceID != "" || notices[1].Kind != model.NotificationAlertBreach {
		t.Fatalf("expected warning, escalation and warning after recovery, got %+v", notices)
	}
}

func TestCapacitySurvivesDockerFailure(t *testing.T) {
	t.Parallel()

	failure := errors.New("fixture unavailable")

	s, _ := testSampler(t, stubStatsLister{listErr: failure})
	if err := s.collect(t.Context()); !errors.Is(err, failure) {
		t.Fatalf("expected listing failure: %v", err)
	}

	if f := s.CapacityForecast(); f.Stale || f.FreeBytes == nil {
		t.Fatalf("no host sample %+v", f)
	}

	s.disableDockerPolling = true

	s.hostRoot = t.TempDir() + "/missing"
	if err := s.collect(t.Context()); err != nil {
		t.Fatal(err)
	}

	if f := s.CapacityForecast(); !f.Stale || f.FreeBytes == nil {
		t.Fatalf("previous sample lost %+v", f)
	}
}
