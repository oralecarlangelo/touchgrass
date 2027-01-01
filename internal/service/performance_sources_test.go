package service

import (
	"net/http"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/config"
	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

func TestTimingLogSourceIsolation(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC().Add(time.Minute)
	at := now.Truncate(time.Minute).Add(-time.Minute)
	performance, db := testPerformance(t, now)
	performance.primaryServiceID = testServiceFE
	performance.sources = []config.PerformanceSource{{Engine: httpLogEngine, ServiceID: testServiceAPI}}
	ctx := t.Context()
	source := "http_log:" + testServiceAPI
	logs := store.NewLogStore(db)

	const valid = `{"req":{"method":"GET","url":"/private","headers":{"secret":"hidden"}},"res":{"statusCode":501},"responseTime":42}`

	line := model.LogLine{Ts: at, ServiceID: testServiceAPI, Stream: "stdout", Container: "demo", Line: valid}
	other := line
	other.ServiceID = testServiceFE
	invalid := line
	invalid.Line = `{"req":{"method":"PAGE"},"res":{"statusCode":200},"responseTime":1}`

	if _, err := logs.InsertBatch(ctx, []model.LogLine{line, invalid, other}); err != nil {
		t.Fatal(err)
	}

	cfg := PerformanceCollectorConfig{
		ServiceID: testServiceAPI, Environment: "observer-tests", Writer: performance.store, Scoped: true,
		HTTP: NewHTTPLogSource(logs, testServiceAPI, model.CollectorCursor{}),
	}
	NewPerformanceCollector(cfg).collect(ctx)

	cursor, err := performance.store.Get(ctx, source)
	if err != nil || cursor.Offset != 2 || !cursor.LastRecordedAt.Equal(at) {
		t.Fatalf("unexpected checkpoint %+v, %v", cursor, err)
	}

	cfg.HTTP = NewHTTPLogSource(logs, testServiceAPI, cursor)
	NewPerformanceCollector(cfg).collect(ctx)

	rows, err := performance.store.ListHTTP(ctx, model.PerformanceRange{Start: at, End: now})
	if err != nil || len(rows) != 1 || rows[0].ServiceID != testServiceAPI ||
		rows[0].RequestCount != 1 || rows[0].ErrorCount != 1 || rows[0].DurationTotalMS != 42 ||
		rows[0].RouteFamily != unknownHTTPDimension || rows[0].Method != http.MethodGet {
		t.Fatalf("unexpected bounded aggregate %+v, %v", rows, err)
	}

	verifyScopedAlert(t, performance, db, now)
}

func verifyScopedAlert(t *testing.T, p *Performance, db *store.DB, now time.Time) {
	t.Helper()

	source := "http_log:" + testServiceAPI

	now = now.Truncate(time.Minute).Add(59 * time.Second)
	p.now = func() time.Time { return now }

	value, available, err := p.AlertValue(t.Context(), testServiceAPI, model.MetricHTTPErrorRate)
	if err != nil || !available || value != 100 {
		t.Fatalf("local alert value %v, available %v, error %v", value, available, err)
	}

	markPerformanceSourceHealthy(t, db, nginxSource, now)
	markPerformanceSourceHealthy(t, db, source, now.Add(-time.Hour))

	_, available, err = p.AlertValue(t.Context(), testServiceAPI, model.MetricHTTPErrorRate)
	if err != nil || available {
		t.Fatalf("stale source borrowed primary success, error %v", err)
	}

	status, err := p.CollectorStatus(t.Context())
	if err != nil || status[len(status)-1].Source != source || !status[len(status)-1].Stale {
		t.Fatalf("missing scoped collector status, error %v", err)
	}
}

func TestScopedDatabaseCursors(t *testing.T) {
	t.Parallel()

	writer := newFakePerformanceWriter()
	for _, id := range []string{"orders", "inventory-batch"} {
		NewPerformanceCollector(PerformanceCollectorConfig{
			ServiceID: id, Scoped: true, Writer: writer, Postgres: fakePostgresSource{}, Redis: fakeRedisSource{},
		}).collect(t.Context())
	}

	for _, key := range []string{"postgres:orders", "postgres:inventory-batch", "redis:orders", "redis:inventory-batch"} {
		if writer.cursors[key].LastSuccessAt.IsZero() {
			t.Errorf("missing source %s", key)
		}
	}
}
