package http

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	nethttp "net/http"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// imageSearchTerm is the free-text image filter used across query tests.
const imageSearchTerm = "web"

func TestParseImageQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    model.ImageQuery
		wantErr bool
	}{
		{
			name: "defaults",
			raw:  "",
			want: model.ImageQuery{Page: 1, PerPage: 25, Sort: "created", Order: "desc", Status: "all"},
		},
		{
			name: "every value",
			raw:  "page=3&per_page=100&q=web&sort=name&order=asc&status=dangling",
			want: model.ImageQuery{Page: 3, PerPage: 100, Q: imageSearchTerm, Sort: "name", Order: "asc", Status: "dangling"},
		},
		{name: "page zero", raw: "page=0", wantErr: true},
		{name: "page text", raw: "page=two", wantErr: true},
		{name: "per page over max", raw: "per_page=101", wantErr: true},
		{name: "bad sort", raw: "sort=random", wantErr: true},
		{name: "bad order", raw: "order=up", wantErr: true},
		{name: "bad status", raw: "status=broken", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			values, err := url.ParseQuery(tt.raw)
			if err != nil {
				t.Fatalf("ParseQuery() error = %v", err)
			}

			got, err := parseImageQuery(values)
			if tt.wantErr {
				if err == nil {
					t.Errorf("parseImageQuery(%q) error = nil, want error", tt.raw)
				}

				return
			}

			if err != nil || got != tt.want {
				t.Errorf("parseImageQuery(%q) = %+v, %v, want %+v", tt.raw, got, err, tt.want)
			}
		})
	}
}

func TestHandleDockerImagesBadQuery(t *testing.T) {
	t.Parallel()

	server, _ := fullTestServer(t)

	status, body := doRequest(t, server, nethttp.MethodGet, "/api/docker/images?sort=random", "")
	if status != nethttp.StatusBadRequest {
		t.Errorf("status = %d, want 400 (body: %s)", status, body)
	}
}

func TestImageChangeHandlers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		method     string
		target     string
		body       string
		wantStatus int
		wantError  string
	}{
		{name: "delete unused", method: nethttp.MethodDelete, target: "/api/docker/images/sha256:harness", wantStatus: nethttp.StatusOK},
		{
			name: "delete unknown", method: nethttp.MethodDelete, target: "/api/docker/images/sha256:missing",
			wantStatus: nethttp.StatusNotFound, wantError: "We couldn't find that image",
		},
		{
			name: "tag new name", method: nethttp.MethodPost, target: "/api/docker/images/sha256:harness/tags",
			body: `{"tag":"app:v9"}`, wantStatus: nethttp.StatusOK,
		},
		{
			name: "tag invalid", method: nethttp.MethodPost, target: "/api/docker/images/sha256:harness/tags",
			body: `{"tag":""}`, wantStatus: nethttp.StatusBadRequest, wantError: "Enter a name",
		},
		{
			name: "tag taken elsewhere", method: nethttp.MethodPost, target: "/api/docker/images/sha256:harness/tags",
			body: `{"tag":"other:v1"}`, wantStatus: nethttp.StatusConflict, wantError: "another image",
		},
		{
			name: "untag only name", method: nethttp.MethodDelete, target: "/api/docker/images/sha256:harness/tags?tag=app:test",
			wantStatus: nethttp.StatusConflict, wantError: "only name",
		},
		{
			name: "untag foreign name", method: nethttp.MethodDelete, target: "/api/docker/images/sha256:harness/tags?tag=web:v1",
			wantStatus: nethttp.StatusNotFound, wantError: "doesn't have that name",
		},
		{
			name: "untag one of two", method: nethttp.MethodDelete, target: "/api/docker/images/sha256:twonames/tags?tag=app:a",
			wantStatus: nethttp.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server, db := fullTestServer(t)

			status, body := doRequest(t, server, tt.method, tt.target, tt.body)
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", status, tt.wantStatus, body)
			}

			if tt.wantError != "" {
				var got errorResponse
				if err := json.Unmarshal(body, &got); err != nil || !strings.Contains(got.Error, tt.wantError) {
					t.Errorf("error body = %s, want %q", body, tt.wantError)
				}
			}

			entries, err := store.NewAuditStore(db).List(t.Context(), "", 50)
			if err != nil {
				t.Fatalf("listing audit: %v", err)
			}

			count := 0

			for _, entry := range entries {
				if entry.Action == model.AuditImageAction {
					count++
				}
			}

			if count != 1 {
				t.Errorf("image audit rows = %d, want 1", count)
			}
		})
	}
}
