package service

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

type timedStorageDaemon struct {
	storageSnapshotDaemon
	starts  []time.Time
	startup time.Duration
}

func (d *timedStorageDaemon) StorageUsage(ctx context.Context) (model.StorageUsage, error) {
	d.starts = append(d.starts, time.Now())
	if len(d.starts) == 1 {
		time.Sleep(d.startup)
	}

	return d.storageSnapshotDaemon.StorageUsage(ctx)
}

func TestStoragePhase(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name                           string
		startup, interval, first, next time.Duration
	}{
		{"short startup", 15 * time.Second, time.Minute, 133 * time.Second, 433 * time.Second},
		{"long startup", 180 * time.Second, 5 * time.Minute, 433 * time.Second, 733 * time.Second},
		{"long interval", 30 * time.Second, 10 * time.Minute, 133 * time.Second, 733 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				daemon := &timedStorageDaemon{startup: tt.startup}
				system := NewSystem(SystemConfig{Docker: daemon, Logger: slog.New(slog.DiscardHandler)})
				start := time.Now()

				go system.runStorageRefresh(ctx, tt.interval)

				synctest.Wait()
				time.Sleep(tt.first - time.Second)
				synctest.Wait()

				if startup := readStorageSnapshot(t, system); !startup.Freshness.Complete || startup.Freshness.Stale {
					t.Fatal("missing startup refresh, duplicate scan or stale inventory")
				}

				system.imageRefresh <- struct{}{}

				synctest.Wait()

				if refreshed := system.ImagesFreshness().ObservedAt; refreshed == nil || !refreshed.Equal(time.Now()) {
					t.Fatal("urgent image requests must not run full scans")
				}

				time.Sleep(tt.next - tt.first + 2*time.Second)
				synctest.Wait()

				want := []time.Time{start, start.Add(tt.first), start.Add(tt.next)}
				if !slices.EqualFunc(daemon.starts, want, time.Time.Equal) {
					t.Fatalf("starts = %v, want %v", daemon.starts, want)
				}

				cancel()
				synctest.Wait()
				time.Sleep(tt.interval * 2)

				if daemon.storageCalls != 3 || daemon.imageCalls != 4 {
					t.Fatal("storage polling continued after shutdown")
				}
			})
		})
	}
}

type delayedImageDaemon struct {
	timedStorageDaemon
}

func (d *delayedImageDaemon) Images(ctx context.Context) ([]docker.Image, error) {
	if d.imageCalls == 1 {
		time.Sleep(4 * time.Second)
	}

	return d.storageSnapshotDaemon.Images(ctx)
}

func TestStorageDelayedTick(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		daemon := &delayedImageDaemon{}
		system := NewSystem(SystemConfig{Docker: daemon, Logger: slog.New(slog.DiscardHandler)})
		start := time.Now()

		go system.runStorageRefresh(ctx, time.Minute)

		synctest.Wait()

		time.Sleep(132 * time.Second)

		system.imageRefresh <- struct{}{}

		synctest.Wait()
		time.Sleep(301 * time.Second)
		synctest.Wait()

		want := []time.Time{start, start.Add(136 * time.Second), start.Add(433 * time.Second)}
		if !slices.EqualFunc(daemon.starts, want, time.Time.Equal) {
			t.Fatalf("starts = %v, want %v", daemon.starts, want)
		}

		cancel()
		synctest.Wait()
		time.Sleep(system.storageMaxAge + time.Second)

		if !readStorageSnapshot(t, system).Freshness.Stale || !system.ImagesFreshness().Stale {
			t.Fatal("expired snapshots must be stale")
		}
	})
}
