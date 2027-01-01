package service

import (
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestResourceRuleRequiresFreshObservations(t *testing.T) {
	t.Parallel()

	s, db := testSampler(t, stubStatsLister{})
	s.interval = time.Minute
	rule := model.AlertRule{ID: 1, ServiceID: testServiceFE, Metric: model.MetricCPU, Threshold: 50}
	now := time.Now().UTC()
	check := func(at time.Time, cpu float64, want int) {
		t.Helper()

		if err := s.metrics.Insert(t.Context(), model.Metric{ServiceID: testServiceFE, ContainerName: "demo", SampledAt: at, CPUPercent: cpu}); err != nil {
			t.Fatal(err)
		}

		if err := s.evaluateRule(t.Context(), rule); err != nil {
			t.Fatal(err)
		}

		if got := notificationCount(t, db); got != want {
			t.Fatalf("cpu=%v at %v got %d notifications, want %d", cpu, at, got, want)
		}
	}
	check(now.Add(-time.Hour), 90, 0)
	check(now.Add(time.Hour), 90, 0)
	check(now.Add(-time.Minute), 90, 1)
	check(now.Add(-time.Hour), 10, 1)
	check(now.Add(-time.Minute), 10, 1)
	check(now.Add(-50*time.Second), 90, 1)
	check(now.Add(-40*time.Second), 10, 1)
	check(now.Add(-30*time.Second), 90, 2)
}

func TestResourceRuleDurationUsesSampleTimes(t *testing.T) {
	t.Parallel()

	s, db := testSampler(t, stubStatsLister{})
	s.interval = 30 * time.Second
	rule := model.AlertRule{ID: 1, ServiceID: testServiceFE, Metric: model.MetricCPU, Threshold: 50, DurationSecs: 60}
	start := time.Now().UTC()
	check := func(seconds, want int) {
		t.Helper()

		if err := s.evaluateThreshold(t.Context(), rule, true, start.Add(time.Duration(seconds)*time.Second)); err != nil {
			t.Fatal(err)
		}

		if got := notificationCount(t, db); got != want {
			t.Fatalf("after %ds got %d notifications, want %d", seconds, got, want)
		}
	}
	check(0, 0)
	check(30, 0)
	check(30, 0)
	check(300, 0)
	check(330, 0)
	check(360, 1)
	check(900, 1)
	check(960, 1)
}
