package http

import (
	nethttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/service"
)

func TestWorkloadWindow(t *testing.T) {
	t.Parallel()
	s, db := fullTestServer(t)
	base := time.Date(2026, 5, 1, 6, 0, 0, 0, time.UTC)
	seedLogLines(t, db, base,
		`app {"workerCpuMs":315,"elapsedMs":1000,"timerLagMs":12,"rssMiB":400}`,
		`{"childCpuMs":42,"wallMs":92,"childPeakRssMiB":120,"queueWaitMs":11,"processCpuMs":999999,"user":"PRIVATE"}`,
		`{"processCpuMs":999999,"wallMs":50}`,
		`{"res":{"statusCode":503},"responseTime":55}`,
		`"GET /PRIVATE HTTP/1.1" 200 1024`,
		`slow request GET /PRIVATE 200 70ms X`,
		`{"childCpuMs":900,"wallMs":15}`,
	)
	path := "/api/services/" + testServiceAPI + "/workload?after=" + base.Format(time.RFC3339) + "&before="

	status, body := doRequest(t, s, nethttp.MethodGet, path+base.Add(6*time.Second).Format(time.RFC3339), "")
	if status != 200 || strings.Contains(string(body), "PRIVATE") {
		t.Fatalf("unexpected workload response status %d or unredacted payload", status)
	}

	got := decodeBodyInto[service.WorkloadReport](t, string(body))
	if got.Jobs != 1 || got.JobCPUMS != 42 || got.WorkerCPUMS != 315 || got.Lines != 6 {
		t.Fatal("incorrect job attribution")
	}

	if got.HTTP != 3 || got.Errors != 1 || got.Timed != 2 || got.MaxQueueMS != 11 || got.MaxResponseMS != 70 {
		t.Fatalf("incorrect workload totals %+v", got)
	}
}

func TestWorkloadRejectsInvalidBounds(t *testing.T) {
	t.Parallel()
	s, _ := fullTestServer(t)
	base := time.Now().UTC().Truncate(time.Second)

	path := "/api/services/" + testServiceAPI + "/workload?after=" + base.Format(time.RFC3339) + "&before="
	for _, until := range []string{"bad", base.Format(time.RFC3339), base.Add(25 * time.Hour).Format(time.RFC3339)} {
		if status, _ := doRequest(t, s, nethttp.MethodGet, path+until, ""); status != 400 {
			t.Fatalf("invalid window accepted %d", status)
		}
	}
}
