package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

type maintenanceStoreStub struct {
	mu        sync.Mutex
	results   []error
	calls     chan struct{}
	duringRun func()
}

func (s *maintenanceStoreStub) Run(_ context.Context, policy model.MaintenancePolicy) (model.MaintenanceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var err error
	if len(s.results) > 0 {
		err = s.results[0]
		s.results = s.results[1:]
	}
	if s.calls != nil {
		s.calls <- struct{}{}
	}

	if s.duringRun != nil {
		s.duringRun()
	}

	return model.MaintenanceResult{RanAt: policy.Now}, err
}

type backupStub struct {
	mu           sync.Mutex
	destinations []string
}

type fileBackupStub struct{}

func (fileBackupStub) Backup(_ context.Context, destination string) error {
	return os.WriteFile(destination, []byte("snapshot"), 0o600)
}

func (b *backupStub) Backup(_ context.Context, destination string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.destinations = append(b.destinations, destination)

	return nil
}

type maintenanceClockStub struct {
	mu    sync.Mutex
	now   time.Time
	ticks chan time.Time
}

func (c *maintenanceClockStub) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *maintenanceClockStub) After(time.Duration) <-chan time.Time {
	return c.ticks
}

func (c *maintenanceClockStub) advance(duration time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(duration)
	now := c.now
	c.mu.Unlock()

	if c.ticks != nil {
		c.ticks <- now
	}
}

func TestMaintenanceRejectsUnsafeBackupPath(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	maintenance := NewMaintenance(MaintenanceConfig{
		Store: &maintenanceStoreStub{}, Backupper: &backupStub{},
		Interval: time.Minute, BackupDir: dir,
	})

	err := maintenance.Backup(context.Background(), filepath.Join(dir, "..", "outside.db"))
	if err == nil {
		t.Fatal("Backup() error = nil, want unsafe-path error")
	}
}

func TestMaintenanceStatusStale(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)
	clock := &maintenanceClockStub{now: now, ticks: make(chan time.Time, 1)}

	maintenance := NewMaintenance(MaintenanceConfig{
		Store: &maintenanceStoreStub{}, Backupper: &backupStub{}, Clock: clock,
		Interval: time.Minute, BackupDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	if status := maintenance.Status(); !status.Stale {
		t.Fatalf("initial Status().Stale = false, want true")
	}
	maintenance.runOnce(context.Background())
	if status := maintenance.Status(); status.Stale || status.LastError != "" {
		t.Fatalf("fresh Status() = %+v", status)
	}
	clock.mu.Lock()
	clock.now = clock.now.Add(3 * time.Minute)
	clock.mu.Unlock()
	if status := maintenance.Status(); !status.Stale {
		t.Fatalf("late Status().Stale = false, want true")
	}
}

func TestMaintenanceSweepFreshness(t *testing.T) {
	t.Parallel()

	const interval = 5 * time.Minute

	start := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	clock := &maintenanceClockStub{now: start}
	store := &maintenanceStoreStub{}
	m := NewMaintenance(MaintenanceConfig{
		Store: store, Backupper: &backupStub{}, Clock: clock,
		Interval: interval, BackupDir: t.TempDir(), Logger: slog.New(slog.DiscardHandler),
	})
	store.duringRun = func() {
		clock.advance(8 * time.Minute)

		if status := m.Status(); status.Stale || !status.LastRunAt.Equal(start) || !status.LastSuccessAt.IsZero() {
			t.Errorf("initial sweep status = %+v", status)
		}

		clock.advance(3 * time.Minute)

		if !m.Status().Stale {
			t.Error("first sweep still healthy after two intervals")
		}
	}

	m.runOnce(t.Context())

	completed := clock.Now()
	if status := m.Status(); status.Stale || !status.LastRunAt.Equal(start) || !status.LastSuccessAt.Equal(completed) {
		t.Errorf("completed sweep status = %+v", status)
	}

	clock.advance(interval)

	store.duringRun = func() {
		clock.advance(8 * time.Minute)

		if status := m.Status(); status.Stale || !status.LastSuccessAt.Equal(completed) {
			t.Errorf("scheduled sweep status = %+v", status)
		}

		clock.advance(3 * time.Minute)

		if !m.Status().Stale {
			t.Error("scheduled sweep still healthy after two intervals")
		}
	}

	m.runOnce(t.Context())

	clock.advance(3 * interval)

	store.duringRun = func() {
		if !m.Status().Stale {
			t.Error("a late start hid a stale sweep before recovery")
		}
	}

	m.runOnce(t.Context())

	if m.Status().Stale {
		t.Error("completed retry should be fresh")
	}
}

func TestMaintenanceLogsSweepDuration(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	clock := &maintenanceClockStub{now: time.Now()}
	m := NewMaintenance(MaintenanceConfig{
		Store:     &maintenanceStoreStub{duringRun: func() { clock.advance(7 * time.Second) }},
		Backupper: &backupStub{}, Clock: clock, BackupDir: t.TempDir(), Logger: slog.New(slog.NewJSONHandler(&buf, nil)),
	})
	m.runOnce(t.Context())

	var record map[string]json.RawMessage
	if err := json.Unmarshal(buf.Bytes(), &record); err != nil {
		t.Fatal(err)
	}

	if string(record["duration_ms"]) != "7000" || record["class_bytes"] == nil || record["over_budget_classes"] == nil {
		t.Fatalf("unexpected sweep fields: %s", buf.String())
	}
}

func TestMaintenanceCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	maintenance := NewMaintenance(MaintenanceConfig{
		Store: &maintenanceStoreStub{}, Backupper: &backupStub{},
		Interval: time.Minute, BackupDir: t.TempDir(),
	})
	done := make(chan struct{})
	go func() {
		maintenance.Run(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run() did not stop after cancellation")
	}
}

func TestMaintenanceContinuesAfterStoreError(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)
	clock := &maintenanceClockStub{now: now, ticks: make(chan time.Time, 1)}
	calls := make(chan struct{}, 2)
	maintenance := NewMaintenance(MaintenanceConfig{
		Store:     &maintenanceStoreStub{results: []error{errors.New("busy"), nil}, calls: calls},
		Backupper: &backupStub{}, Clock: clock, Interval: time.Minute,
		BackupDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		maintenance.Run(ctx)
		close(done)
	}()

	<-calls
	clock.advance(time.Minute)
	<-calls
	cancel()
	<-done

	status := maintenance.Status()
	if status.LastError != "" || status.LastSuccessAt.IsZero() {
		t.Fatalf("Status() after recovery = %+v", status)
	}
}

func TestMaintenancePrunesOldSQLiteBackups(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)
	clock := &maintenanceClockStub{now: now, ticks: make(chan time.Time, 1)}

	maintenance := NewMaintenance(MaintenanceConfig{
		Store: &maintenanceStoreStub{}, Backupper: fileBackupStub{}, Clock: clock,
		Interval: time.Minute, BackupInterval: time.Hour, BackupDir: dir, BackupKeep: 2,
		Logger: slog.New(slog.DiscardHandler),
	})
	if err := os.WriteFile(filepath.Join(dir, "keep-me.txt"), []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}

	for range 3 {
		maintenance.runOnce(context.Background())
		clock.mu.Lock()
		clock.now = clock.now.Add(time.Hour)
		clock.mu.Unlock()
	}

	matches, err := filepath.Glob(filepath.Join(dir, "touchgrass-*.db"))
	if err != nil {
		t.Fatal(err)
	}

	if len(matches) != 2 {
		t.Fatalf("retained snapshots = %v, want newest 2", matches)
	}

	if _, err := os.Stat(filepath.Join(dir, "keep-me.txt")); err != nil {
		t.Fatalf("unrelated file was changed: %v", err)
	}
}

func TestMaintenanceReusesRecentSQLiteBackupAfterRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Date(2026, 11, 2, 6, 30, 0, 0, time.UTC)
	recent := now.Add(-time.Hour)
	name := "touchgrass-" + recent.Format("20060102T150405Z") + ".db"

	if err := os.WriteFile(filepath.Join(dir, name), []byte("snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}

	backupper := &backupStub{}
	maintenance := NewMaintenance(MaintenanceConfig{
		Store: &maintenanceStoreStub{}, Backupper: backupper,
		Clock:    &maintenanceClockStub{now: now, ticks: make(chan time.Time, 1)},
		Interval: time.Minute, BackupInterval: 24 * time.Hour, BackupDir: dir,
		Logger: slog.New(slog.DiscardHandler),
	})

	maintenance.runOnce(context.Background())

	backupper.mu.Lock()
	defer backupper.mu.Unlock()

	if len(backupper.destinations) != 0 {
		t.Fatalf("backup destinations = %v, want recent snapshot reused", backupper.destinations)
	}
}

type scheduledBackupFunc func(string) error

func (f scheduledBackupFunc) Backup(_ context.Context, path string) error {
	return f(path)
}

func TestMaintenanceRequiresBoundedBackupProgress(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	clock := &maintenanceClockStub{now: start}
	m := NewMaintenance(MaintenanceConfig{
		Store: &maintenanceStoreStub{}, Clock: clock, BackupDir: t.TempDir(), Logger: slog.New(slog.DiscardHandler),
	})
	m.backupper = scheduledBackupFunc(func(path string) error {
		clock.advance(11 * time.Minute)

		if !m.Status().Stale {
			t.Error("snapshot without any output kept scheduler healthy")
		}

		if err := os.WriteFile(path, []byte("snapshot"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(path, clock.Now(), clock.Now()); err != nil {
			t.Fatal(err)
		}

		if status := m.Status(); status.Stale || !status.LastSuccessAt.Equal(start) {
			t.Errorf("progressing snapshot status = %+v", status)
		}

		clock.advance(11 * time.Minute)

		if !m.Status().Stale {
			t.Error("stalled snapshot kept scheduler healthy")
		}

		clock.advance(maxBackupGrace - 22*time.Minute + time.Second)

		if err := os.Chtimes(path, clock.Now(), clock.Now()); err != nil {
			t.Fatal(err)
		}

		if !m.Status().Stale {
			t.Error("progress extended health past the hard limit")
		}

		return errors.New("snapshot failed")
	})

	if m.runOnce(t.Context()) {
		t.Error("failed snapshot requested immediate retry")
	}

	if status := m.Status(); status.LastError != "snapshot failed" || !status.Stale {
		t.Errorf("failure was masked: %+v", status)
	}
}

func TestMaintenanceCatchesUpAfterLongBackup(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	clock := &maintenanceClockStub{now: start}
	store := &maintenanceStoreStub{}
	m := NewMaintenance(MaintenanceConfig{
		Store: store, Clock: clock, BackupDir: t.TempDir(), Logger: slog.New(slog.DiscardHandler),
		Backupper: scheduledBackupFunc(func(string) error {
			clock.advance(12 * time.Minute)

			return nil
		}),
	})

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	var calls int

	store.duringRun = func() {
		calls++
		if calls == 2 {
			cancel()

			if status := m.Status(); status.Stale || !status.LastSuccessAt.Equal(start) {
				t.Errorf("catch-up status = %+v", status)
			}

			clock.advance(11 * time.Minute)

			if !m.Status().Stale {
				t.Error("stalled catch-up stayed healthy")
			}
		}
	}

	m.Run(ctx)

	if calls != 2 || !m.Status().LastSuccessAt.Equal(clock.Now()) {
		t.Errorf("expected two successful sweeps without a timer tick, got %d, status = %+v", calls, m.Status())
	}
}
