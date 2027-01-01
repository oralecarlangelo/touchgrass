package http

import (
	"encoding/json"
	nethttp "net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/service"
	"github.com/oralecarlangelo/touchgrass/internal/store"
	"github.com/oralecarlangelo/touchgrass/internal/testfixture"
)

const (
	diagnosticAction = "diagnose_service"
	diagnosticEnv    = "test"
	diagnosticSecret = "sensitive"
)

func (f developerFixture) diagnostics(t *testing.T, logs bool) developerFixture {
	t.Helper()

	params := service.Management{
		Label: "investigation", Subject: testDevUsername, Environment: diagnosticEnv,
		Services: []string{sampleID}, Logs: logs, Diagnostics: true,
	}

	issued, err := f.server.developer.Manage(t.Context(), defaultLoginUsername, "create", "", params)
	if err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(issued)
	if err != nil {
		t.Fatal(err)
	}

	var result struct {
		Token string
		Grant store.Grant
	}

	if err := json.Unmarshal(data, &result); err != nil || !result.Grant.Diagnostics {
		t.Fatal("missing diagnostics permission")
	}

	f.id, f.token = result.Grant.ID, result.Token

	return f
}

func TestDeveloperDiagnosticAccess(t *testing.T) {
	t.Parallel()
	f := newDeveloperFixture(t)

	const args = `{"service":"billing-worker"}`

	f.request(t, diagnosticAction, args, 403)
	f = f.diagnostics(t, false)
	f.request(t, "search_logs", args, 403)
	f.request(t, diagnosticAction, `{"service":"docs-site"}`, 403)
	f.request(t, diagnosticAction, `{"service":"billing-worker","source":"sdk"}`, 403)
	f.request(t, diagnosticAction, `{"service":"billing-worker","after":"2024-01-01T00:00:00Z","before":"2024-01-02T00:00:01Z"}`, 403)
	f.request(t, diagnosticAction, `{"service":"billing-worker","before":"2999-01-01T00:00:00Z"}`, 403)

	if !strings.Contains(f.request(t, "identity", "{}", 200), `"Diagnostics":true`) {
		t.Fatal("diagnostics missing from the pinned grant")
	}

	out := f.request(t, diagnosticAction, `{"service":"billing-worker","after":"2024-01-01T00:00:00Z","before":"2024-01-02T00:00:00Z"}`, 200)
	if !strings.Contains(out, `"bucket_minutes":24`) || strings.Contains(out, "peak_cpu_percent") {
		t.Fatal("expected an empty historical day without invented CPU samples")
	}

	if _, err := f.server.developer.Manage(t.Context(), defaultLoginUsername, "revoke", f.id, service.Management{}); err != nil {
		t.Fatal(err)
	}

	f.request(t, diagnosticAction, args, 403)
}

func TestDeveloperDiagnosticEvidence(t *testing.T) {
	t.Parallel()
	f := newDeveloperFixture(t)
	at := time.Now().UTC().Truncate(time.Minute).Add(-time.Minute)
	seedDiagnosticEvidence(t, f.db, at)

	const args = `{"service":"billing-worker"}`

	withLogs := f.diagnostics(t, true)
	if strings.Contains(withLogs.request(t, diagnosticAction, args, 200), "workload") {
		t.Fatal("container diagnostics require explicit manifest access")
	}

	manifest := map[string]service.Manifest{sampleID: {
		Environment: diagnosticEnv, Owner: "local", Revision: "r1", Containers: true,
	}}

	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(f.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	only := f.diagnostics(t, false)
	out := only.request(t, diagnosticAction, args, 200)

	checkDiagnosticProjection(t, out)

	out = withLogs.request(t, diagnosticAction, args, 200)
	if !strings.Contains(out, `"log_lines":42`) || !strings.Contains(out, `"jobCpuMs":234`) || strings.Contains(out, diagnosticSecret) {
		t.Fatal("expected numeric workload evidence only")
	}

	history, err := store.NewDeveloperStore(f.db).History(t.Context())
	if err != nil || len(history) == 0 || history[0].Action != diagnosticAction ||
		history[0].Target != sampleID || history[0].After == "" || history[0].Before == "" {
		t.Fatal("missing diagnostic audit")
	}
}

func checkDiagnosticProjection(t *testing.T, out string) {
	t.Helper()

	for _, want := range []string{
		`"peak_cpu_percent":210`, `"peak_memory_bytes":768`, `"failed_deployments":1`,
		`"postgres_connections":9`, `"redis_evictions":0`, `"http_requests":2`, `"kind":"latency"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}

	for _, value := range []string{diagnosticSecret, "workload", "log_lines", `"peak_cpu_percent":999`} {
		if strings.Contains(out, value) {
			t.Fatalf("unexpected evidence %s", value)
		}
	}
}

func seedDiagnosticEvidence(t *testing.T, db *store.DB, at time.Time) {
	t.Helper()
	ctx := t.Context()
	perf := store.NewPerformanceStore(db)

	must := func(err error) {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}
	}

	must(store.NewMetricStore(db).InsertBatch(ctx, []model.Metric{
		{ServiceID: sampleID, SampledAt: at, CPUPercent: 210, MemBytes: 768, ContainerName: diagnosticSecret},
		{ServiceID: testfixture.GenericOther, SampledAt: at, CPUPercent: 999, ContainerName: diagnosticSecret},
	}))

	_, err := store.NewDeployStore(db).Record(ctx, model.Deploy{
		ServiceID: sampleID, CreatedAt: at, Type: "deploy", Outcome: "failure", Notes: diagnosticSecret,
	})
	must(err)

	httpRow := model.HTTPMetricBucket{
		BucketStart: at, ServiceID: sampleID, Environment: diagnosticEnv, Method: nethttp.MethodGet, RouteFamily: "other",
		StatusClass: 2, Upstream: diagnosticSecret, Histogram: model.HTTPHistogram{Counts: [10]int64{0, 2}},
		RequestCount: 2, IngestKey: "current",
	}

	must(perf.UpsertHTTP(ctx, httpRow))

	httpRow.Environment, httpRow.IngestKey = "other", "excluded"
	must(perf.UpsertHTTP(ctx, httpRow))

	httpRow.Environment, httpRow.IngestKey = diagnosticEnv, "prior"
	httpRow.BucketStart = at.Add(-15 * time.Minute)
	httpRow.Histogram.Counts = [10]int64{2}
	must(perf.UpsertHTTP(ctx, httpRow))

	must(perf.UpsertPostgres(ctx, model.PostgresMetricBucket{
		BucketStart: at, ServiceID: sampleID, Environment: diagnosticEnv, Metric: "connections_total", Value: 9,
	}))
	must(perf.UpsertRedis(ctx, model.RedisMetricBucket{
		BucketStart: at, ServiceID: sampleID, Environment: diagnosticEnv, Metric: "evicted_keys",
	}))
	must(perf.UpsertLogVolume(ctx, model.LogVolumeBucket{
		BucketStart: at, ServiceID: sampleID, Environment: diagnosticEnv, Severity: model.LogLevelError, LineCount: 42, IngestKey: "sample",
	}))

	_, err = store.NewLogStore(db).InsertBatch(ctx, []model.LogLine{
		{Ts: at, ServiceID: sampleID, Stream: "stdout", Container: diagnosticSecret, Line: `{"childCpuMs":234,"wallMs":280,"message":"sensitive"}`},
	})
	must(err)
}
