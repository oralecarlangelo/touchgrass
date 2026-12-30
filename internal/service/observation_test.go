package service

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestObservePairKeepsReleaseTarget(t *testing.T) {
	t.Setenv("TOUCHGRASS_OBSERVE_PAIRS", "book=billing/orders-api")

	def := model.Service{ID: "book", ComposeProject: "billing", Strategy: model.StrategyRecreate, Config: json.RawMessage(`{"service":"orders-api-green"}`)}

	got, err := observedServices(def)
	if err != nil || !slices.Equal(got, []string{"orders-api-blue", "orders-api-green"}) {
		t.Fatalf("observation %v %v", got, err)
	}

	names, err := serviceNames(def)
	if err != nil || !slices.Equal(names, []string{"orders-api-green"}) {
		t.Fatal("changed release mapping")
	}

	def.ComposeProject = testOtherProject

	got, err = observedServices(def)
	if err != nil || len(got) != 1 {
		t.Fatal("cross-project alias")
	}
}

func TestCoverageGapRecoversOnce(t *testing.T) {
	t.Parallel()
	_, db := testSampler(t, stubStatsLister{})
	d := NewDiagnostics(DiagnosticsConfig{DB: db})

	start := time.Now().UTC()
	for i := range 5 {
		now := start.Add(time.Duration(i) * time.Minute)

		var at time.Time
		if i >= 3 {
			at = now
		}

		d.reportGap(t.Context(), testServiceFE, "metrics", now, at, 30*time.Second)
	}

	if n := notificationCount(t, db); n != 2 {
		t.Fatalf("wanted one alert and one recovery, got %d", n)
	}
}
