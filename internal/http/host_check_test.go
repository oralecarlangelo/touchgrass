package http

import (
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHostCheckSummary(t *testing.T) {
	t.Parallel()

	server, _ := fullTestServer(t)
	server.hostCheckFile = filepath.Join(t.TempDir(), "report.json")

	data := `{"label":"Queue review","state":"review","checked_at":"` + time.Now().UTC().Format(time.RFC3339) +
		`","counts":{"retry_limit":2},"private":"discard_me"}`
	if err := os.WriteFile(server.hostCheckFile, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	const endpoint = "/api/security/summary"

	for _, authenticated := range []bool{false, true} {
		req := httptest.NewRequestWithContext(t.Context(), nethttp.MethodGet, endpoint, nil)
		if authenticated {
			req.AddCookie(viewerCookie(t, server))
		}

		rec := httptest.NewRecorder()
		server.handler.ServeHTTP(rec, req)

		body := rec.Body.String()
		if strings.Contains(body, "discard_me") || strings.Contains(body, server.hostCheckFile) {
			t.Fatal("unexpected host report details")
		}

		if !authenticated {
			if rec.Code != nethttp.StatusUnauthorized || strings.Contains(body, "retry_limit") {
				t.Fatal("unprotected report")
			}

			continue
		}

		if rec.Code != nethttp.StatusOK || !strings.Contains(body, `"retry_limit":2`) || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unexpected summary %d %s", rec.Code, body)
		}
	}
}

func TestHostCheckValidation(t *testing.T) {
	t.Parallel()

	const (
		unavailableState = "unavailable"
		errorState       = "error"
	)

	now := time.Now().UTC()

	path := filepath.Join(t.TempDir(), "report.json")
	if readHostCheck("", now) != nil || readHostCheck(path, now).State != unavailableState {
		t.Fatal("missing and unconfigured reports must differ")
	}

	if err := os.WriteFile(path, []byte(`{"label":"Queue review","state":"ok","checked_at":"`+now.Format(time.RFC3339Nano)+`","counts":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if readHostCheck(path, now).State != "ok" {
		t.Fatal("empty aggregate can represent a successful check")
	}

	for _, tt := range []struct {
		state, counts string
		age           time.Duration
		want          string
	}{
		{state: "review", counts: `{"retry_limit":1}`, age: 35 * time.Minute, want: "stale"},
		{state: errorState, counts: `{"retry_limit":1}`, want: errorState},
		{state: "ok", counts: `{"email@domain":1}`, want: unavailableState},
		{state: "ok", counts: `{"retry_limit":-1}`, want: unavailableState},
		{state: "ok", counts: `{"retry_limit":null}`, want: unavailableState},
		{state: "ok", counts: `{"retry_limit":1}`, age: -time.Minute, want: unavailableState},
		{state: "ok", counts: strings.Repeat(" ", 4097) + `{"retry_limit":1}`, want: unavailableState},
	} {
		data := `{"label":"Queue review","checked_at":"` + now.Add(-tt.age).Format(time.RFC3339Nano) + `","state":"` + tt.state + `","counts":` + tt.counts + `}`
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}

		got := readHostCheck(path, now)
		if got.State != tt.want || got.Counts != nil {
			t.Fatalf("unexpected state %s, want %s", got.State, tt.want)
		}
	}
}
