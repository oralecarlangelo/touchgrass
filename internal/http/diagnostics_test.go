package http

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/config"
	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/service"
)

func TestDiagnosticAccess(t *testing.T) {
	t.Parallel()
	s, db := fullTestServer(t)

	const endpoint = "/api/diagnostics/host:docker"

	admin, viewer := authCookie(t, s), viewerCookie(t, s)

	status, _ := requestWithCookie(t, s, admin, http.MethodPost, endpoint+"/profiles", `{"generation":"a"}`)
	if status != http.StatusConflict {
		t.Fatalf("disabled profile status=%d", status)
	}

	s.diagnostics = service.NewDiagnostics(service.DiagnosticsConfig{Settings: config.Diagnostics{Enabled: true}, DB: db})
	if err := db.SaveResources(t.Context(), []model.ResourceSample{{ID: "host:docker", Name: "docker", At: time.Now(), Generation: "a"}}); err != nil {
		t.Fatal(err)
	}

	status, data := requestWithCookie(t, s, viewer, http.MethodGet, endpoint, "")

	var result struct {
		Samples  []model.ResourceSample
		Ready    bool
		Profiles []service.Profile
	}
	if status != http.StatusOK || json.Unmarshal(data, &result) != nil || result.Ready || len(result.Samples) != 1 || len(result.Profiles) != 0 {
		t.Fatalf("unexpected history %d %s", status, data)
	}

	status, _ = requestWithCookie(t, s, viewer, http.MethodGet, endpoint+"/processes?generation=a", "")
	if status != http.StatusForbidden {
		t.Fatalf("viewer read processes: %d", status)
	}

	status, _ = requestWithCookie(t, s, admin, http.MethodGet, endpoint+"/processes?generation=b", "")
	if status != http.StatusConflict {
		t.Fatalf("stale generation accepted: %d", status)
	}
}
