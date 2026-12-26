package service

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/config"
	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

const (
	demoTarget     = "host:docker"
	demoGeneration = "fixture-generation"
	profileActor   = "profile-operator"
)

func profileFixture(t *testing.T) *Diagnostics {
	t.Helper()
	db := openInventoryDB(t)
	ctx := t.Context()

	inventory := store.NewContainerStore(db)
	if err := inventory.Reconcile(ctx, model.InventoryBatch{ObservedAt: time.Now(), Complete: true}); err != nil {
		t.Fatal(err)
	}

	if err := db.SaveResources(ctx, []model.ResourceSample{{ID: demoTarget, Generation: demoGeneration, Name: "docker", At: time.Now()}}); err != nil {
		t.Fatal(err)
	}

	_, err := store.NewUserStore(db).Create(ctx, model.User{Username: profileActor, AllServices: true, Role: model.RoleAdmin}, "")
	if err != nil {
		t.Fatal(err)
	}

	d := NewDiagnostics(DiagnosticsConfig{
		Settings: config.Diagnostics{Enabled: true, Capture: true}, DB: db, Logger: slog.Default(),
		Inventory: NewFleetInventory(FleetInventoryConfig{Containers: inventory, Interval: time.Minute}),
		Audit:     NewAudit(store.NewServiceStore(db), store.NewAuditStore(db)), Busy: func(string) bool { return false },
	})
	d.gen = func(string) (string, error) { return demoGeneration, nil }
	d.leader = func(string) (string, error) { return "worker-pid", nil }
	d.ready = func(context.Context, string) error { return nil }
	d.jobs = make(chan *captureJob, 1)

	var counter uint64

	d.cpu = func() (cpuSample, bool) { counter++; return cpuSample{total: counter * 10, idle: counter * 9}, true }
	d.capture = func(context.Context, string, string) ([]model.ProfileStack, error) {
		return []model.ProfileStack{{Frames: []string{"entry", "task"}, Count: 10}}, nil
	}

	return d
}

func startFixture(t *testing.T, d *Diagnostics) *captureJob {
	t.Helper()

	if _, err := d.StartProfile(t.Context(), demoTarget, demoGeneration, profileActor); err != nil {
		t.Fatal(err)
	}

	return <-d.jobs
}

func TestProfileLifecycle(t *testing.T) {
	t.Parallel()
	d := profileFixture(t)
	ctx := t.Context()

	job := startFixture(t, d)
	if _, err := d.StartProfile(ctx, demoTarget, demoGeneration, profileActor); err == nil {
		t.Fatal("missing cooldown")
	}

	rows, reason := d.execute(ctx, job)
	d.finish(ctx, job, rows, reason)

	got := d.Profiles(demoTarget)
	if len(got) != 1 || got[0].State != profileComplete || len(got[0].Stacks) != 1 {
		t.Fatalf("capture failed: %v", got)
	}

	if list, err := d.cfg.Audit.List(ctx, "", 10); err != nil || len(list) != 2 {
		t.Fatalf("missing capture audit: %v %v", list, err)
	}

	job.result.StartedAt = time.Now().Add(-2 * time.Hour)

	if len(d.Profiles(demoTarget)) != 0 {
		t.Fatal("expired profile retained")
	}
}

func TestProfileSafety(t *testing.T) {
	t.Parallel()
	d := profileFixture(t)

	ctx := t.Context()
	if _, err := d.StartProfile(ctx, demoTarget, "stale", profileActor); err == nil {
		t.Fatal("accepted stale generation")
	}

	d.cfg.Busy = func(string) bool { return true }
	if _, err := d.StartProfile(ctx, demoTarget, demoGeneration, profileActor); err == nil {
		t.Fatal("accepted deployment")
	}

	d.cfg.Busy = func(string) bool { return false }

	job := startFixture(t, d)
	if d.CancelProfile(ctx, "host:containerd", job.result.ID, profileActor) {
		t.Fatal("cancelled another target")
	}

	if !d.CancelProfile(ctx, demoTarget, job.result.ID, profileActor) {
		t.Fatal("failed to cancel")
	}

	rows, reason := d.execute(ctx, job)
	d.finish(ctx, job, rows, reason)

	if reason != profileCancelled || job.result.State != profileCancelled {
		t.Fatal(reason)
	}

	d.leader = func(string) (string, error) { return "replacement", nil }
	if d.sameTarget(ctx, job) {
		t.Fatal("followed replacement process")
	}
}

func TestProfileRevokedWhileSampling(t *testing.T) {
	t.Parallel()
	d := profileFixture(t)
	job := startFixture(t, d)
	users := store.NewUserStore(d.cfg.DB)

	d.capture = func(ctx context.Context, _, _ string) ([]model.ProfileStack, error) {
		user, err := users.ByUsername(ctx, profileActor)
		if err != nil {
			return nil, err
		}

		user.DisabledAt = new(time.Now())

		return []model.ProfileStack{{Frames: []string{"revoked"}, Count: 5}}, users.Update(ctx, user)
	}
	if rows, reason := d.execute(t.Context(), job); reason != profileUnsafe || len(rows) != 0 {
		t.Fatal("retained revoked result", reason)
	}
}

func TestProtectedRoute(t *testing.T) {
	t.Parallel()

	end := time.Now()

	const family = "auth"

	b := model.HTTPMetricBucket{RouteFamily: family, Method: http.MethodPost, RequestCount: 30, BucketStart: end.Add(-time.Minute)}
	if healthyRoute(nil, family, end) || healthyRoute([]model.HTTPMetricBucket{b}, "other", end) {
		t.Fatal("no matching telemetry")
	}

	if !healthyRoute([]model.HTTPMetricBucket{b}, family, end) {
		t.Fatal("healthy traffic blocked")
	}

	b.Histogram.Counts[8] = 2
	if healthyRoute([]model.HTTPMetricBucket{b}, family, end) {
		t.Fatal("missed slow responses")
	}

	b.Method = http.MethodOptions
	if healthyRoute([]model.HTTPMetricBucket{b}, family, end) {
		t.Fatal("preflight counted")
	}
}
