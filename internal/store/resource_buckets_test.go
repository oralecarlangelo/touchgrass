package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestResourceRetention(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := t.Context()
	start := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	const target = "worker"

	low, high := 10.0, 30.0
	count := uint64(1234)

	samples := []model.ResourceSample{
		{ID: target, Generation: "first", At: start, CPU: &low, Memory: &count},
		{ID: target, Generation: "first", At: start.Add(time.Minute), CPU: &high},
		{ID: target, Generation: "second", At: start.Add(2 * time.Minute)},
	}
	for range 2 {
		if err := db.SaveResources(ctx, samples); err != nil {
			t.Fatal(err)
		}
	}

	if got, err := db.Resources(ctx, "", start); err != nil || len(got) != 1 || got[0].Generation != "second" {
		t.Fatalf("latest: %+v %v", got, err)
	}

	if got, err := db.Resources(ctx, target, start); err != nil || len(got) != 3 || got[0].WriteBPS != nil {
		t.Fatalf("history: %+v %v", got, err)
	}

	verifyRollup(t, db, start, count, target)
}

func verifyRollup(t *testing.T, db *DB, start time.Time, count uint64, target string) {
	t.Helper()

	ctx := t.Context()
	for i := range 3 {
		if err := db.SaveResources(ctx, []model.ResourceSample{{ID: "other", At: start.Add(24*time.Hour + time.Duration(i)*time.Minute)}}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := db.Resources(ctx, target, start)
	if err != nil || len(got) != 2 || *got[0].CPU != 20 || *got[0].Memory != count || got[1].CPU != nil {
		t.Fatalf("hourly: %+v %v", got, err)
	}

	if err := db.SaveResources(ctx, []model.ResourceSample{{ID: "other", At: start.Add(8 * 24 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}

	if got, err := db.Resources(ctx, target, start); err != nil || len(got) != 0 {
		t.Fatalf("expired: %+v %v", got, err)
	}
}

func TestResourceAuditMigration(t *testing.T) {
	t.Parallel()
	db := openMigratedThrough(t, "0035")
	ctx := t.Context()
	execAll(t, db,
		"INSERT INTO audit(id,actor,action,result) VALUES(101,'ops','security_acknowledge','success')",
		"INSERT INTO audit(id,actor,action,result) VALUES(102,'ops','service_update','success')",
		"DELETE FROM audit WHERE id=102",
	)

	if _, err := db.MigrateUp(ctx); err != nil {
		t.Fatal(err)
	}

	audit := NewAuditStore(db)

	id, err := audit.Insert(ctx, model.Audit{Actor: "ops", Action: model.AuditProfile, Result: model.AuditSuccess})
	if err != nil || id != 103 {
		t.Fatalf("sequence: %d %v", id, err)
	}

	rows, err := audit.List(ctx, "", 10)
	if err != nil || len(rows) != 2 || rows[1].Action != "security_acknowledge" {
		t.Fatalf("audit rows: %v %v", rows, err)
	}
}

func TestResourceCooldownAndScope(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := t.Context()
	inbox := NewNotificationStore(db)
	target := model.ResourceSample{ID: "queue", Generation: "one", ServiceID: testServiceAPI}

	start := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	for _, minute := range []int{0, 0, 1, 29, 30, 31} {
		if minute == 31 {
			target.Generation = "two"
		}

		target.At = start.Add(time.Duration(minute) * time.Minute)

		if err := db.SaveResources(ctx, []model.ResourceSample{target}); err != nil {
			t.Fatal(err)
		}

		finding := ResourceDecision{Sample: target, Signal: "memory", Breach: true, Title: "Increasing memory"}
		if err := inbox.RecordResources(ctx, []ResourceDecision{finding}); err != nil {
			t.Fatal(err)
		}
	}

	notes, err := inbox.ListForServices(ctx, []string{testServiceAPI}, 10)
	if err != nil || len(notes) != 3 || !notes[1].CreatedAt.Equal(start.Add(30*time.Minute)) {
		t.Fatalf("cooldown and new generation: %v %v", notes, err)
	}

	if n, err := inbox.CountUnreadForServices(ctx, []string{"unrelated"}); err != nil || n != 0 {
		t.Fatalf("unexpected unrelated notifications: %d %v", n, err)
	}
}

func TestResourceAnonymousGrowth(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := t.Context()
	start := time.Now().UTC().Truncate(time.Minute)
	end := start.Add(30 * time.Minute)

	const oldGeneration = "old"

	small, large := uint64(100), uint64(250)
	samples := []model.ResourceSample{
		{ID: "a", Generation: oldGeneration, At: start, Anon: &large},
		{ID: "b", Generation: oldGeneration, At: start, Anon: &small},
		{ID: "c", Generation: oldGeneration, At: start, Anon: &small},
		{ID: "a", Generation: oldGeneration, At: end, Anon: &small},
		{ID: "b", Generation: oldGeneration, At: end, Anon: &large},
		{ID: "c", Generation: "new", At: end, Anon: &large},
	}

	if err := db.SaveResources(ctx, samples); err != nil {
		t.Fatal(err)
	}

	latest, err := db.Resources(ctx, "", end)
	if err != nil || len(latest) != 3 {
		t.Fatalf("latest: %v %v", latest, err)
	}

	if latest[0].AnonGrowth == nil || *latest[0].AnonGrowth != -150 || latest[1].AnonGrowth == nil || *latest[1].AnonGrowth != 150 {
		t.Fatalf("signed growth: %+v", latest)
	}

	if latest[2].AnonGrowth != nil {
		t.Fatal("growth spans a restart")
	}

	history, err := db.Resources(ctx, "a", start)
	if err != nil || len(history) != 2 || history[1].AnonGrowth != nil {
		t.Fatalf("historical growth: %v %v", history, err)
	}
}

func TestResourceAlertHistory(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 53, 0, time.UTC)
	end := model.ResourceSample{ID: "queue", Generation: "current", ServiceID: "workers", At: now}
	first := end
	first.At = now.Add(-64 * time.Minute)
	cpu, writes, anon := 5.5, 11.5, uint64(123)
	first.CPU, first.Anon, first.WriteBPS = &cpu, &anon, &writes
	previous, next, otherService, otherGeneration := end, end, end, end
	previous.At = now.Add(-65 * time.Minute)
	next.At = now.Add(time.Minute)
	otherService.ServiceID = "service-b"
	otherGeneration.Generation = "old"

	if err := db.SaveResources(ctx, []model.ResourceSample{
		previous, first, end, next, otherService, otherGeneration,
	}); err != nil {
		t.Fatal(err)
	}

	got, err := db.ResourceAlertHistory(ctx, end)
	if err != nil {
		t.Fatal(err)
	}

	first.At = first.At.Truncate(time.Minute)
	end.At = end.At.Truncate(time.Minute)

	if !reflect.DeepEqual(got, []model.ResourceSample{first, end}) {
		t.Fatalf("expected only two boundary observations with original counters, got %+v", got)
	}
}
