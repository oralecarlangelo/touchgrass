package http

import (
	"encoding/json"
	"fmt"
	nethttp "net/http"
	"slices"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

func TestProjectCoverageAcrossPages(t *testing.T) {
	t.Parallel()

	const website = "website"

	server, db := fullTestServer(t)
	now := time.Now().UTC()
	seedCoverage(t, db, website, now)

	page := fetchCoveragePage(t, server, "coverage=projects&limit=1&offset=1&project=website&filter=running")
	if len(page.Containers) != 1 || page.Containers[0].Project != website {
		t.Fatalf("expected one website row, got %+v", page.Containers)
	}

	want := []model.ProjectCoverage{
		{Project: website, Recent: 1, Stale: 1, Stopped: 1, Absent: 1, Managed: 1},
		{Project: "website-dev", Missing: 501},
		{Missing: 1},
	}
	if page.Coverage == nil || page.Coverage.AsOf.Before(now) || !slices.Equal(page.Coverage.Projects, want) {
		t.Fatalf("coverage = %+v, want %+v", page.Coverage, want)
	}

	exact := fetchCoveragePage(t, server, "project=website")
	if len(exact.Containers) != 4 || exact.Coverage != nil {
		t.Fatal("project filter included similarly named projects or unsolicited coverage")
	}

	running := fetchCoveragePage(t, server, "project=website&filter=running")
	if len(running.Containers) != 2 {
		t.Fatal("absent containers must not count as running")
	}

	standalone := fetchCoveragePage(t, server, "project=")
	if len(standalone.Containers) != 1 || standalone.Containers[0].ID != "solo" {
		t.Fatalf("standalone containers = %+v", standalone.Containers)
	}
}

func fetchCoveragePage(t *testing.T, server *Server, query string) containerListResponse {
	t.Helper()

	status, body := doRequest(t, server, nethttp.MethodGet, "/api/system/containers?"+query, "")
	if status != nethttp.StatusOK {
		t.Fatalf("container status = %d, want 200", status)
	}

	var page containerListResponse
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}

	return page
}

func seedCoverage(t *testing.T, db *store.DB, website string, now time.Time) {
	t.Helper()

	const stopped = "exited"

	seedContainerInventory(t, db, model.InventoryBatch{
		ObservedAt: now.Add(-time.Hour), Complete: true,
		Instances: []model.ContainerInstance{
			{ID: "absent", Name: "absent", ComposeProject: website, State: testRunningState, Classification: model.ContainerClassificationManaged},
			{ID: "retired", Name: "retired", ComposeProject: "old", State: testRunningState},
		},
	})

	instances := []model.ContainerInstance{
		{ID: "fresh", Name: "api", ComposeProject: website, State: testRunningState, Classification: model.ContainerClassificationManaged},
		{ID: "late", Name: "jobs", ComposeProject: website, State: testRunningState},
		{ID: "idle", Name: "mail", ComposeProject: website, State: stopped},
		{ID: "solo", Name: "standalone", State: testRunningState},
	}

	for i := range 501 {
		name := fmt.Sprintf("worker-%03d", i)
		instances = append(instances, model.ContainerInstance{
			ID: name, Name: name, ComposeProject: "website-dev", State: testRunningState,
		})
	}

	seedContainerInventory(t, db, model.InventoryBatch{ObservedAt: now, Complete: true, Instances: instances})

	for _, sample := range []model.ContainerSample{
		{ContainerID: "fresh", ContainerName: "api", State: testRunningState, SampledAt: now},
		{ContainerID: "late", ContainerName: "jobs", State: testRunningState, SampledAt: now.Add(-2 * time.Minute)},
	} {
		if err := store.NewFleetStore(db).InsertContainer(t.Context(), sample); err != nil {
			t.Fatal(err)
		}
	}
}
