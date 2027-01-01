package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestHTTPHistogramBoundariesAndMerge(t *testing.T) {
	t.Parallel()

	histogram := model.HTTPHistogram{}
	for _, value := range []float64{10, 10.001, 25, 50, 100, 250, 500, 1000, 2500, 5000, 5000.001} {
		histogram.Observe(value)
	}

	want := [10]int64{1, 2, 1, 1, 1, 1, 1, 1, 1, 1}
	if histogram.Counts != want {
		t.Fatalf("histogram counts = %v, want %v", histogram.Counts, want)
	}

	other := model.HTTPHistogram{Counts: [10]int64{1, 0, 0, 0, 0, 0, 0, 0, 0, 1}}
	histogram.Merge(other)
	want[0]++
	want[9]++
	if histogram.Counts != want {
		t.Fatalf("merged histogram = %v, want %v", histogram.Counts, want)
	}
}

func TestPerformanceStoreHTTPUpsertIsIdempotent(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	store := NewPerformanceStore(db)
	ctx := context.Background()
	bucket := testHTTPBucket("batch-1")

	if err := store.UpsertHTTP(ctx, bucket); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertHTTP(ctx, bucket); err != nil {
		t.Fatal(err)
	}

	got, err := store.ListHTTP(ctx, model.PerformanceRange{Start: bucket.BucketStart.Add(-time.Minute), End: bucket.BucketStart.Add(time.Minute), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].RequestCount != bucket.RequestCount || got[0].Histogram != bucket.Histogram {
		t.Fatalf("ListHTTP() = %+v", got)
	}
}

func TestPerformanceStoreHTTPAddsDistinctBatches(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	store := NewPerformanceStore(db)
	ctx := context.Background()
	first := testHTTPBucket("batch-1")
	second := testHTTPBucket("batch-2")

	if err := store.UpsertHTTP(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertHTTP(ctx, second); err != nil {
		t.Fatal(err)
	}

	got, err := store.ListHTTP(ctx, model.PerformanceRange{Start: first.BucketStart.Add(-time.Minute), End: first.BucketStart.Add(time.Minute), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].RequestCount != 4 || got[0].Histogram.Counts[3] != 4 {
		t.Fatalf("merged bucket = %+v", got)
	}
}

func TestPerformanceStoreHourlyRollupAndEmptyRead(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	store := NewPerformanceStore(db)
	ctx := context.Background()
	first := testHTTPBucket("batch-1")
	second := testHTTPBucket("batch-2")
	second.BucketStart = second.BucketStart.Add(time.Minute)

	for _, bucket := range []model.HTTPMetricBucket{first, second} {
		if err := store.UpsertHTTP(ctx, bucket); err != nil {
			t.Fatal(err)
		}
	}

	got, err := store.ListHTTPHourly(ctx, model.PerformanceRange{Start: first.BucketStart.Truncate(time.Hour), End: first.BucketStart.Truncate(time.Hour).Add(time.Hour), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].RequestCount != 4 {
		t.Fatalf("hourly rollup = %+v", got)
	}

	empty, err := store.ListHTTP(ctx, model.PerformanceRange{Start: first.BucketStart.Add(24 * time.Hour), End: first.BucketStart.Add(25 * time.Hour), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty ListHTTP() = %#v, want []", empty)
	}
}

func TestPerformanceStoreBoundedRetention(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	store := NewPerformanceStore(db)
	ctx := context.Background()
	base := testHTTPBucket("batch-0")
	for index := range 5 {
		bucket := base
		bucket.BucketStart = base.BucketStart.Add(time.Duration(index) * time.Minute)
		bucket.IngestKey = "batch-" + string(rune('0'+index))
		if err := store.UpsertHTTP(ctx, bucket); err != nil {
			t.Fatal(err)
		}
	}

	deleted, err := store.TrimHTTPBefore(ctx, base.BucketStart.Add(5*time.Minute), 2)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 {
		t.Fatalf("TrimHTTPBefore() = %d, want 2", deleted)
	}

	remaining, err := store.ListHTTP(ctx, model.PerformanceRange{Start: base.BucketStart.Add(-time.Minute), End: base.BucketStart.Add(10 * time.Minute), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 3 {
		t.Fatalf("remaining rows = %d, want 3", len(remaining))
	}
}

func TestMaintenanceRetainsPerformanceInBoundedBatches(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	performance := NewPerformanceStore(db)
	ctx := context.Background()
	base := testHTTPBucket("retention-0")
	for index := range 3 {
		bucket := base
		bucket.BucketStart = base.BucketStart.Add(time.Duration(index) * time.Minute)
		bucket.IngestKey = "retention-" + string(rune('0'+index))
		if err := performance.UpsertHTTP(ctx, bucket); err != nil {
			t.Fatal(err)
		}
	}

	result, err := NewMaintenanceStore(db).Run(ctx, model.MaintenancePolicy{
		Now: base.BucketStart.Add(24 * time.Hour), RetentionPerformance: time.Hour,
		RetentionPerformanceHourly: 30 * 24 * time.Hour, BatchSize: 1, MaxBytes: 1 << 30,
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.DeletedRows != 2 || result.DeletedByTable["http_metric_buckets"] != 1 ||
		result.DeletedByTable["performance_ingest_batches"] != 1 {
		t.Fatalf("maintenance result = %+v", result)
	}
}

func TestPerformanceStoreNativeMetricsAreIdempotent(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	performance := NewPerformanceStore(db)
	ctx := context.Background()
	minute := time.Date(2026, 10, 16, 2, 3, 0, 0, time.UTC)
	postgres := model.PostgresMetricBucket{BucketStart: minute, ServiceID: "tn-api", Environment: "prod", Metric: "xact_commit", Value: 120, Delta: 20}
	statement := model.PostgresStatementBucket{BucketStart: minute, ServiceID: "tn-api", Environment: "prod", QueryID: "42", Calls: 3, TotalExecMS: 12.5, Rows: 4}
	redis := model.RedisMetricBucket{BucketStart: minute, ServiceID: "tn-api", Environment: "prod", Metric: "command_calls", CommandFamily: "read", Value: 50, Delta: 5}

	for range 2 {
		if err := performance.UpsertPostgres(ctx, postgres); err != nil {
			t.Fatal(err)
		}
		if err := performance.UpsertPostgresStatement(ctx, statement); err != nil {
			t.Fatal(err)
		}
		if err := performance.UpsertRedis(ctx, redis); err != nil {
			t.Fatal(err)
		}
	}

	postgresRows, err := performance.ListPostgres(ctx, model.PerformanceRange{ServiceID: "tn-api", Start: minute, End: minute.Add(time.Minute)})
	if err != nil || len(postgresRows) != 1 || postgresRows[0].Delta != 20 {
		t.Fatalf("postgres rows = %+v, %v", postgresRows, err)
	}
	statementRows, err := performance.ListPostgresStatements(ctx, model.PerformanceRange{ServiceID: "tn-api", Start: minute, End: minute.Add(time.Minute)})
	if err != nil || len(statementRows) != 1 || statementRows[0].Calls != 3 {
		t.Fatalf("statement rows = %+v, %v", statementRows, err)
	}
	redisRows, err := performance.ListRedis(ctx, model.PerformanceRange{ServiceID: "tn-api", Start: minute, End: minute.Add(time.Minute)})
	if err != nil || len(redisRows) != 1 || redisRows[0].Delta != 5 {
		t.Fatalf("redis rows = %+v, %v", redisRows, err)
	}
}

func TestPerformanceStoreRejectsUnboundedNativeDimensions(t *testing.T) {
	t.Parallel()

	performance := NewPerformanceStore(openTestDB(t))
	err := performance.UpsertRedis(context.Background(), model.RedisMetricBucket{
		BucketStart: time.Now(), ServiceID: "tn-api", Environment: "prod",
		Metric: "command_calls", CommandFamily: "customer_email_lookup", Value: 1,
	})
	if err == nil {
		t.Fatal("expected unbounded command family to be rejected")
	}
}

func TestPerformanceStoreLogVolumeAndEventsAreIdempotent(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	performance := NewPerformanceStore(db)
	ctx := context.Background()
	minute := time.Date(2026, 10, 16, 4, 5, 0, 0, time.UTC)
	volume := model.LogVolumeBucket{
		BucketStart: minute, ServiceID: "tn-api", Environment: "prod",
		Severity: "error", LineCount: 2, IngestKey: "batch-1",
	}
	event := model.ContainerEvent{
		SourceEventID: "event-1", OccurredAt: minute,
		ServiceID: "tn-api", Environment: "prod", EventType: "oom", ContainerName: "api-1",
	}
	for range 2 {
		if err := performance.UpsertLogVolume(ctx, volume); err != nil {
			t.Fatal(err)
		}
		if err := performance.UpsertContainerEvent(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	volumes, err := performance.ListLogVolume(ctx, model.PerformanceRange{Start: minute, End: minute.Add(time.Minute)})
	if err != nil || len(volumes) != 1 || volumes[0].LineCount != 2 {
		t.Fatalf("log volumes = %+v, %v", volumes, err)
	}
	events, err := performance.ListContainerEvents(ctx, model.PerformanceRange{Start: minute, End: minute.Add(time.Minute)})
	if err != nil || len(events) != 1 || events[0].EventType != "oom" {
		t.Fatalf("container events = %+v, %v", events, err)
	}
}

func testHTTPBucket(ingestKey string) model.HTTPMetricBucket {
	return model.HTTPMetricBucket{
		BucketStart: time.Date(2026, 10, 16, 1, 2, 0, 0, time.UTC),
		ServiceID:   "tn-api", Environment: "prod", Method: "GET",
		RouteFamily: "account_orders", Upstream: "blue", StatusClass: 2,
		Histogram:    model.HTTPHistogram{Counts: [10]int64{0, 0, 0, 2}},
		RequestCount: 2, ErrorCount: 0, DurationTotalMS: 200,
		UpstreamConnectTotalMS: 10, UpstreamHeaderTotalMS: 40, UpstreamResponseTotalMS: 180,
		BytesSent: 4096, RequestBytes: 1024, IngestKey: ingestKey,
	}
}

func TestBrowserBucketsStayOutOfHTTPReads(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	store := NewPerformanceStore(db)
	ctx := context.Background()
	bucket := testHTTPBucket("page-1")
	bucket.Method = "PAGE"

	if err := store.UpsertHTTP(ctx, bucket); err != nil {
		t.Fatal(err)
	}

	query := model.PerformanceRange{Start: bucket.BucketStart, End: bucket.BucketStart.Add(time.Minute), Limit: 10}

	rows, err := store.ListHTTP(ctx, query)
	if err != nil || len(rows) != 0 {
		t.Fatalf("unexpected server samples %v: %v", rows, err)
	}

	query.BrowserKind = "PAGE"

	rows, err = store.ListHTTP(ctx, query)
	if err != nil || len(rows) != 1 || rows[0].Method != "PAGE" {
		t.Fatalf("browser samples %v: %v", rows, err)
	}
}

func TestNativeMetricsKeepNewestWindow(t *testing.T) {
	t.Parallel()

	metrics := NewPerformanceStore(openTestDB(t))
	ctx := t.Context()
	start := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)

	query := model.PerformanceRange{
		ServiceID: "billing-writer", Start: start, End: start.Add(3 * time.Minute), Limit: 2,
	}
	for minute := range 3 {
		at := start.Add(time.Duration(minute) * time.Minute)

		if err := metrics.UpsertPostgres(ctx, model.PostgresMetricBucket{
			BucketStart: at, ServiceID: query.ServiceID, Environment: "local", Metric: "connections_total",
		}); err != nil {
			t.Fatal(err)
		}

		if err := metrics.UpsertRedis(ctx, model.RedisMetricBucket{
			BucketStart: at, ServiceID: query.ServiceID, Environment: "local", Metric: "evicted_keys",
		}); err != nil {
			t.Fatal(err)
		}
	}

	pg, err := metrics.ListPostgres(ctx, query)
	if err != nil || len(pg) != 2 || !pg[0].BucketStart.Equal(start.Add(time.Minute)) ||
		!pg[1].BucketStart.Equal(start.Add(2*time.Minute)) {
		t.Fatalf("expected latest two postgres samples in order, got %v, %v", pg, err)
	}

	redis, err := metrics.ListRedis(ctx, query)
	if err != nil || len(redis) != 2 || !redis[0].BucketStart.Equal(start.Add(time.Minute)) ||
		!redis[1].BucketStart.Equal(start.Add(2*time.Minute)) {
		t.Fatalf("expected latest two redis samples in order, got %v, %v", redis, err)
	}
}

func TestPerformanceStoreSumHTTPGroupsByMethodRouteAndUpstream(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	store := NewPerformanceStore(db)
	ctx := context.Background()
	blue, green, post, page := testHTTPBucket("blue"), testHTTPBucket("green"), testHTTPBucket("post"), testHTTPBucket("page")
	green.Upstream = "green"
	post.Method = "POST"
	page.Method = "PAGE"
	later, failed := testHTTPBucket("later"), testHTTPBucket("failed")
	later.BucketStart = blue.BucketStart.Add(2 * time.Hour)
	failed.StatusClass, failed.ErrorCount = 5, 2

	for _, bucket := range []model.HTTPMetricBucket{blue, green, post, page, later, failed} {
		if err := store.UpsertHTTP(ctx, bucket); err != nil {
			t.Fatal(err)
		}
	}

	// Summed dimensions and the ingest key are absent from a total.
	total := func(bucket model.HTTPMetricBucket) model.HTTPMetricBucket {
		bucket.BucketStart, bucket.StatusClass = time.Time{}, 0
		bucket.ServiceID, bucket.Environment, bucket.IngestKey = "", "", ""

		return bucket
	}
	blueTotal := total(blue)
	blueTotal.RequestCount, blueTotal.ErrorCount, blueTotal.DurationTotalMS = 6, 2, 600
	blueTotal.UpstreamConnectTotalMS, blueTotal.UpstreamHeaderTotalMS, blueTotal.UpstreamResponseTotalMS = 30, 120, 540
	blueTotal.BytesSent, blueTotal.RequestBytes, blueTotal.Histogram.Counts[3] = 12288, 3072, 6

	hour := blue.BucketStart.Truncate(time.Hour)
	window := model.PerformanceRange{Start: hour, End: hour.Add(3 * time.Hour), Limit: 1}
	narrowed, empty, browser := window, window, window
	narrowed.Method, narrowed.RouteFamily = post.Method, post.RouteFamily
	empty.RouteFamily = "checkout"
	browser.BrowserKind = page.Method

	tests := []struct {
		name  string
		query model.PerformanceRange
		want  []model.HTTPMetricBucket
	}{
		{name: "every route and upstream", query: window, want: []model.HTTPMetricBucket{blueTotal, total(green), total(post)}},
		{name: "one method and route", query: narrowed, want: []model.HTTPMetricBucket{total(post)}},
		{name: "no samples", query: empty, want: []model.HTTPMetricBucket{}},
		{name: "browser samples", query: browser, want: []model.HTTPMetricBucket{total(page)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			minute, err := store.SumHTTP(ctx, tt.query)
			if err != nil || minute == nil || !slices.Equal(minute, tt.want) {
				t.Errorf("SumHTTP() = %+v, %v, want %+v", minute, err, tt.want)
			}

			hourly, err := store.SumHTTPHourly(ctx, tt.query)
			if err != nil || hourly == nil || !slices.Equal(hourly, tt.want) {
				t.Errorf("SumHTTPHourly() = %+v, %v, want %+v", hourly, err, tt.want)
			}
		})
	}
}

func TestPerformanceStoreSumHTTPCoversWindowsPastTheRowBudget(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	ctx := context.Background()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

	// 10,050 one-minute rows; only the newest 50 belong to the checkout route.
	if _, err := db.sql.ExecContext(ctx, `WITH RECURSIVE minutes(n) AS (
			SELECT 0 UNION ALL SELECT n + 1 FROM minutes WHERE n < 10049
		)
		INSERT INTO http_metric_buckets
			(bucket_start, service_id, environment, method, route_family, upstream, status_class, request_count, updated_at)
		SELECT strftime('%Y-%m-%dT%H:%M:00', '2026-10-01', '+' || n || ' minutes') || '.000000000Z',
			'orders', 'prod', 'GET', CASE WHEN n < 10000 THEN 'catalog' ELSE 'checkout' END, 'api', 2, 1, ''
		FROM minutes`); err != nil {
		t.Fatal(err)
	}

	totals, err := NewPerformanceStore(db).SumHTTP(ctx, model.PerformanceRange{
		ServiceID: "orders", Start: start, End: start.Add(10050 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(totals) != 2 || totals[0].RequestCount != 10000 || totals[1].RouteFamily != "checkout" || totals[1].RequestCount != 50 {
		t.Fatalf("totals = %+v, want every row including the newest route", totals)
	}
}
