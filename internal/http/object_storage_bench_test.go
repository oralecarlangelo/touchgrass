//go:build integration

package http

import (
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/objectstore"
)

// TestObjectListingTiming measures GET /api/storage/objects against a local
// S3-compatible server. It runs only when TG_BENCH_S3_ENDPOINT is set; see
// docs/superpowers/evidence/file-browser-performance.md.
func TestObjectListingTiming(t *testing.T) { //nolint:paralleltest // timing measurement must run alone
	endpoint := os.Getenv("TG_BENCH_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TG_BENCH_S3_ENDPOINT not set")
	}

	bucket := os.Getenv("TG_BENCH_S3_BUCKET")
	server, _ := fullTestServer(t)
	path := filepath.Join(t.TempDir(), "storage.json")

	if err := objectstore.Save(path, objectstore.Config{
		Endpoint:  endpoint,
		Region:    "us-east-1",
		AccessKey: os.Getenv("TG_BENCH_S3_ACCESS"),
		SecretKey: os.Getenv("TG_BENCH_S3_SECRET"),
		Buckets:   []string{bucket},
	}); err != nil {
		t.Fatal(err)
	}

	client, err := objectstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	server.objects = client

	direct := make([]time.Duration, 0, 20)

	for range 21 {
		start := time.Now()

		if _, err := client.List(t.Context(), bucket, objectstore.ListOptions{Prefix: "flat/"}); err != nil {
			t.Fatal(err)
		}

		direct = append(direct, time.Since(start))
	}

	direct = direct[1:]
	slices.Sort(direct)
	t.Logf("direct objectstore.List prefix=flat/ median=%s min=%s", direct[len(direct)/2], direct[0])

	cookie := authCookie(t, server) // login once; password hashing is not part of the listing

	for _, query := range []string{"&prefix=flat/", "&prefix=flat/&limit=100", "&prefix=flat/&limit=1000", "&prefix="} {
		durations := make([]time.Duration, 0, 20)
		entries := 0

		for range 21 {
			req := httptest.NewRequestWithContext(t.Context(), nethttp.MethodGet, "/api/storage/objects?bucket="+bucket+query, nil)
			req.AddCookie(cookie)

			rec := httptest.NewRecorder()
			start := time.Now()

			server.handler.ServeHTTP(rec, req)

			elapsed := time.Since(start)
			status, body := rec.Code, rec.Body.Bytes()

			if status != nethttp.StatusOK {
				t.Logf("%s: status %d: %s", query, status, body)
				break
			}

			var page objectstore.Page
			if err := json.Unmarshal(body, &page); err != nil {
				t.Fatal(err)
			}

			entries = len(page.Objects)

			durations = append(durations, elapsed)
		}

		if len(durations) < 2 {
			continue
		}

		durations = durations[1:] // first call warms the connection
		slices.Sort(durations)
		t.Logf("query=%q entries=%d calls=%d median=%s p90=%s min=%s",
			query, entries, len(durations), durations[len(durations)/2], durations[len(durations)*9/10], durations[0])
	}
}
