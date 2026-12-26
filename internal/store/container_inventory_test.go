package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestContainerStoreReconcilePersistsStoppedContainer(t *testing.T) {
	t.Parallel()

	store := NewContainerStore(openTestDB(t))
	now := time.Now().UTC().Truncate(time.Millisecond)
	err := store.Reconcile(context.Background(), model.InventoryBatch{
		ObservedAt: now,
		Complete:   true,
		Instances: []model.ContainerInstance{{
			ID:             "stopped-id",
			Name:           "worker-1",
			State:          "exited",
			Classification: model.ContainerClassificationUnknown,
		}},
	})
	if err != nil {
		t.Fatalf("Reconcile() error = %v, want nil", err)
	}

	got, err := store.Get(context.Background(), "stopped-id")
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if got.State != "exited" || !got.Current || !got.Present {
		t.Errorf("Get() = %+v, want current present exited container", got)
	}
	if !got.FirstSeenAt.Equal(now) || !got.LastSeenAt.Equal(now) {
		t.Errorf("Get() timestamps = (%v, %v), want %v", got.FirstSeenAt, got.LastSeenAt, now)
	}
}

func TestContainerStoreMarksApprovedOrManagedAbsenceMissingExpected(t *testing.T) {
	t.Parallel()
	store := NewContainerStore(openTestDB(t))
	ctx := context.Background()
	now := time.Now().UTC()
	if err := store.Reconcile(ctx, model.InventoryBatch{ObservedAt: now, Complete: true, Instances: []model.ContainerInstance{
		{ID: "managed", Name: "managed", Classification: model.ContainerClassificationManaged},
		{ID: "approved", Name: "approved", Classification: model.ContainerClassificationApprovedObserved},
		{ID: "unknown", Name: "unknown", Classification: model.ContainerClassificationUnknown},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Reconcile(ctx, model.InventoryBatch{ObservedAt: now.Add(time.Minute), Complete: true}); err != nil {
		t.Fatal(err)
	}
	current, err := store.List(ctx, model.ContainerQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(current) != 2 {
		t.Fatalf("current containers = %+v, want two missing expected", current)
	}
	for _, instance := range current {
		if instance.Classification != model.ContainerClassificationMissingExpected || instance.Present || !instance.Current {
			t.Fatalf("missing expected instance = %+v", instance)
		}
	}
}

func TestContainerStoreListAllRunningIsNotPageLimited(t *testing.T) {
	t.Parallel()
	store := NewContainerStore(openTestDB(t))
	instances := make([]model.ContainerInstance, 501)
	for index := range instances {
		instances[index] = model.ContainerInstance{
			ID: fmt.Sprintf("container-%03d", index), Name: fmt.Sprintf("container-%03d", index),
			State: "running", Classification: model.ContainerClassificationUnknown,
		}
	}
	if err := store.Reconcile(context.Background(), model.InventoryBatch{
		ObservedAt: time.Now().UTC(), Complete: true, Instances: instances,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := store.ListAllRunning(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 501 {
		t.Fatalf("running containers = %d, want 501", len(got))
	}
}

func TestContainerStoreReconcileKeepsNameReuseDistinct(t *testing.T) {
	t.Parallel()

	store := NewContainerStore(openTestDB(t))
	ctx := context.Background()
	first := time.Now().UTC().Add(-time.Minute).Truncate(time.Millisecond)
	second := first.Add(time.Minute)

	for _, batch := range []model.InventoryBatch{
		{ObservedAt: first, Complete: true, Instances: []model.ContainerInstance{{ID: "old-id", Name: "api-1", State: "exited"}}},
		{ObservedAt: second, Complete: true, Instances: []model.ContainerInstance{{ID: "new-id", Name: "api-1", State: "running"}}},
	} {
		if err := store.Reconcile(ctx, batch); err != nil {
			t.Fatalf("Reconcile() error = %v, want nil", err)
		}
	}

	got, err := store.List(ctx, model.ContainerQuery{IncludeHistorical: true, Limit: 10})
	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	if len(got) != 2 {
		t.Fatalf("List() length = %d, want 2", len(got))
	}

	byID := map[string]model.ContainerInstance{got[0].ID: got[0], got[1].ID: got[1]}
	if byID["old-id"].Current || byID["old-id"].Present || byID["old-id"].AbsentAt == nil {
		t.Errorf("old instance = %+v, want historical and absent", byID["old-id"])
	}
	if !byID["new-id"].Current || !byID["new-id"].Present {
		t.Errorf("new instance = %+v, want current and present", byID["new-id"])
	}
}

func TestContainerStoreReconcileDoesNotMarkMissingOnIncompleteBatch(t *testing.T) {
	t.Parallel()

	store := NewContainerStore(openTestDB(t))
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := store.Reconcile(ctx, model.InventoryBatch{ObservedAt: now, Complete: true, Instances: []model.ContainerInstance{
		{ID: "api-id", Name: "api-1"},
		{ID: "worker-id", Name: "worker-1"},
	}}); err != nil {
		t.Fatalf("initial Reconcile() error = %v, want nil", err)
	}
	if err := store.Reconcile(ctx, model.InventoryBatch{ObservedAt: now.Add(time.Second), Complete: false, Instances: []model.ContainerInstance{
		{ID: "api-id", Name: "api-1"},
	}}); err != nil {
		t.Fatalf("incomplete Reconcile() error = %v, want nil", err)
	}

	worker, err := store.Get(ctx, "worker-id")
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if !worker.Current || !worker.Present || worker.AbsentAt != nil {
		t.Errorf("worker after incomplete batch = %+v, want unchanged current presence", worker)
	}
}

func TestContainerStoreListReturnsNonNilEmpty(t *testing.T) {
	t.Parallel()

	store := NewContainerStore(openTestDB(t))
	got, err := store.List(context.Background(), model.ContainerQuery{})
	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("List() = %#v, want non-nil empty slice", got)
	}
}

func TestMigration0019PreservesLegacyFleetSamples(t *testing.T) {
	t.Parallel()

	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open() error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if _, err := db.sql.ExecContext(ctx, schemaTable); err != nil {
		t.Fatalf("creating migration ledger: %v", err)
	}
	files, err := migrationList()
	if err != nil {
		t.Fatalf("migrationList() error = %v", err)
	}
	for _, file := range files {
		if file.version == "0019" {
			break
		}
		if err := db.apply(ctx, file); err != nil {
			t.Fatalf("apply(%s) error = %v", file.version, err)
		}
	}

	_, err = db.sql.ExecContext(ctx, `INSERT INTO container_samples
		(sampled_at, container_name, project, managed, service_id, state, cpu_percent, mem_bytes, mem_limit, restarts)
		VALUES (?, 'legacy-api-1', 'legacy', 1, 'tn-api', 'running', 3, 4, 5, 6)`, formatTime(time.Now().UTC()))
	if err != nil {
		t.Fatalf("inserting legacy sample: %v", err)
	}
	if err := db.apply(ctx, migration{version: "0019", name: "0019_container_inventory.sql"}); err != nil {
		t.Fatalf("apply(0019) error = %v", err)
	}

	var name string
	var containerID *string
	if err := db.sql.QueryRowContext(ctx, "SELECT container_name, container_id FROM container_samples").Scan(&name, &containerID); err != nil {
		t.Fatalf("querying legacy sample: %v", err)
	}
	if name != "legacy-api-1" || containerID != nil {
		t.Errorf("legacy sample = (%q, %v), want preserved name and null container id", name, containerID)
	}
}

func TestContainerMetricsMigrationLeavesExistingSampleTimeUnknown(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	db := openMigratedThrough(t, "0031")
	at := formatTime(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))

	if _, err := db.sql.ExecContext(ctx, `INSERT INTO container_instances
		(container_id, name, state, first_seen_at, last_seen_at, updated_at, cpu_percent)
		VALUES ('api-old', 'api-1', 'running', ?, ?, ?, 7)`, at, at, at); err != nil {
		t.Fatal(err)
	}

	applied, err := db.MigrateUp(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(applied, []string{"0032", "0033", "0034", "0035", "0036"}) {
		t.Fatalf("applied migrations = %v, want [0032 0033 0034 0035 0036]", applied)
	}

	legacy, err := NewContainerStore(db).Get(ctx, "api-old")
	if err != nil {
		t.Fatal(err)
	}

	if legacy.SampledAt != nil || legacy.CPUPercent == nil || *legacy.CPUPercent != 7 {
		t.Fatalf("legacy metrics = %+v, want existing CPU with unknown sample time", legacy)
	}
}

func TestContainerMetricsSampleTimeFollowsMeasurementsNotInventory(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	db := openTestDB(t)
	containers := NewContainerStore(db)
	fleet := NewFleetStore(db)
	sampledAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	instance := model.ContainerInstance{ID: "api-original", Name: "api-1", State: "running"}

	reconcile := func(instance model.ContainerInstance, at time.Time) {
		t.Helper()

		if err := containers.Reconcile(ctx, model.InventoryBatch{
			ObservedAt: at, Complete: true, Instances: []model.ContainerInstance{instance},
		}); err != nil {
			t.Fatal(err)
		}
	}
	reconcile(instance, sampledAt.Add(-time.Second))

	sample := model.ContainerSample{
		ContainerID: instance.ID, ContainerName: instance.Name, State: instance.State,
		SampledAt: sampledAt, CPUPercent: 30, MemBytes: 4096,
	}
	insert := func() {
		t.Helper()

		if err := fleet.InsertContainer(ctx, sample); err != nil {
			t.Fatal(err)
		}
	}
	insert()

	heartbeatAt := sampledAt.Add(time.Minute)
	reconcile(instance, heartbeatAt)

	got := requireFleetContainer(t, containers, instance.ID)
	if !got.LastSeenAt.Equal(heartbeatAt) {
		t.Fatalf("last seen = %v, want %v", got.LastSeenAt, heartbeatAt)
	}

	assertFleetMetrics(t, got, sample)

	sample.SampledAt = heartbeatAt.Add(time.Second)
	sample.CPUPercent = 41

	insert()
	assertFleetMetrics(t, requireFleetContainer(t, containers, instance.ID), sample)

	// The same name with a new Docker ID must not inherit the old metrics.
	replacement := instance
	replacement.ID = "api-replacement"
	reconcile(replacement, heartbeatAt.Add(2*time.Second))
	assertNoFleetMetrics(t, requireFleetContainer(t, containers, replacement.ID))

	instance.State = "exited"
	reconcile(instance, heartbeatAt.Add(3*time.Second))
	assertNoFleetMetrics(t, requireFleetContainer(t, containers, instance.ID))
}

func requireFleetContainer(t *testing.T, containers *ContainerStore, id string) model.ContainerInstance {
	t.Helper()

	got, err := containers.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func assertFleetMetrics(t *testing.T, got model.ContainerInstance, sample model.ContainerSample) {
	t.Helper()

	if got.SampledAt == nil || !got.SampledAt.Equal(sample.SampledAt) ||
		got.CPUPercent == nil || *got.CPUPercent != sample.CPUPercent ||
		got.MemBytes == nil || *got.MemBytes != sample.MemBytes {
		t.Fatalf("sample time = %v, CPU = %v, memory = %v, want corresponding metrics from %v",
			got.SampledAt, got.CPUPercent, got.MemBytes, sample.SampledAt)
	}
}

func assertNoFleetMetrics(t *testing.T, got model.ContainerInstance) {
	t.Helper()

	if got.SampledAt != nil || got.CPUPercent != nil || got.MemBytes != nil {
		t.Fatalf("metrics = %+v, want nil", got)
	}
}
