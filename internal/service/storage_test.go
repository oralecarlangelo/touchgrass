package service

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

type storageSnapshotDaemon struct {
	stubDaemonQuerier
	storageCalls int
	imageCalls   int
	usage        model.StorageUsage
	err          error
}

func (d *storageSnapshotDaemon) Images(ctx context.Context) ([]docker.Image, error) {
	d.imageCalls++
	return d.stubDaemonQuerier.Images(ctx)
}

func (d *storageSnapshotDaemon) StorageUsage(context.Context) (model.StorageUsage, error) {
	d.storageCalls++
	return d.usage, d.err
}

func TestStorageSnapshotsAreImmediateAndPreserveLastSuccess(t *testing.T) {
	t.Parallel()

	size := int64(1234)
	daemon := &storageSnapshotDaemon{
		stubDaemonQuerier: stubDaemonQuerier{images: []docker.Image{{ID: "generic-image", Size: 1234}}},
		usage:             model.StorageUsage{SampledAt: time.Now(), ImageLayersBytes: &size, Entries: []model.StorageEntry{{ID: "generic-volume", Kind: "volume"}}},
	}
	system := NewSystem(SystemConfig{Docker: daemon, Logger: slog.New(slog.DiscardHandler)})

	checkColdStorageSnapshot(t, system, daemon)

	system.refreshStorage(t.Context())

	fresh := readStorageSnapshot(t, system)
	if fresh.Freshness.Stale || !fresh.Freshness.Complete || len(fresh.Entries) != 1 {
		t.Fatalf("bad fresh snapshot: %+v", fresh)
	}

	daemon.err = errors.New("daemon unavailable")
	daemon.imagesErr = daemon.err

	system.refreshStorage(t.Context())

	stale := readStorageSnapshot(t, system)
	if !stale.Freshness.Stale || stale.ImageLayersBytes == nil || *stale.ImageLayersBytes != size || len(stale.Entries) != 1 {
		t.Fatalf("failed refresh lost last good data: %+v", stale)
	}

	images := readImageSnapshot(t, system)
	if len(images) != 1 || !system.ImagesFreshness().Stale {
		t.Fatal("failed image refresh lost prior inventory or freshness")
	}

	checkStorageSnapshotIsolation(t, system, daemon)
}

func TestStorageSnapshotAgesWithoutSuccessfulRefresh(t *testing.T) {
	t.Parallel()

	system := NewSystem(SystemConfig{Docker: &storageSnapshotDaemon{}, Logger: slog.New(slog.DiscardHandler)})
	observed := time.Now().Add(-time.Hour)
	system.storageMaxAge = time.Minute
	system.storage.Freshness = model.CollectionFreshness{ObservedAt: &observed, Complete: true}
	system.imagesFreshness = system.storage.Freshness

	usage := readStorageSnapshot(t, system)
	if !usage.Freshness.Stale || !system.ImagesFreshness().Stale {
		t.Fatal("old snapshots must age to stale")
	}
}

func readStorageSnapshot(t *testing.T, system *System) model.StorageUsage {
	t.Helper()

	usage, err := system.StorageUsage(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return usage
}

func readImageSnapshot(t *testing.T, system *System) []model.ImageView {
	t.Helper()

	images, err := system.Images(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return images
}

func checkStorageSnapshotIsolation(t *testing.T, system *System, daemon *storageSnapshotDaemon) {
	t.Helper()

	calls := daemon.storageCalls

	for range 100 {
		snapshot := readStorageSnapshot(t, system)
		snapshot.Entries[0].ID = "caller-mutation"
	}

	preserved := readStorageSnapshot(t, system)
	if daemon.storageCalls != calls || preserved.Entries[0].ID != "generic-volume" {
		t.Fatal("reads triggered collection or mutated shared entries")
	}
}

func checkColdStorageSnapshot(t *testing.T, system *System, daemon *storageSnapshotDaemon) {
	t.Helper()

	cold := readStorageSnapshot(t, system)
	if !cold.Freshness.Stale || cold.Freshness.ObservedAt != nil || cold.ImageLayersBytes != nil {
		t.Fatalf("cold snapshot must be explicitly unknown: %+v", cold)
	}

	readImageSnapshot(t, system)

	if daemon.storageCalls != 0 || daemon.imageCalls != 0 {
		t.Fatal("cache reads called Docker")
	}
}

const (
	storageKindContainer = "container"
	storageKindVolume    = "volume"
	storageNewVolume     = "new-volume"
)

func TestApplyStorageKeepsPartialResults(t *testing.T) {
	t.Parallel()

	timeout := func(part string) docker.StoragePartError {
		return docker.StoragePartError{Part: part, Duration: time.Second, Err: context.DeadlineExceeded}
	}
	previous := model.StorageUsage{
		ImageLayersBytes: new(int64(700)),
		Entries:          []model.StorageEntry{{ID: "old-container", Kind: storageKindContainer, SizeBytes: new(int64(5))}, {ID: "old-volume", Kind: storageKindVolume, SizeBytes: new(int64(9))}},
	}
	fresh := model.StorageUsage{ImageLayersBytes: new(int64(800)), Entries: []model.StorageEntry{{ID: storageNewVolume, Kind: storageKindVolume, SizeBytes: new(int64(50))}}}

	tests := []struct {
		name        string
		seed        bool
		usage       model.StorageUsage
		err         error
		wantObserve bool
		wantIDs     []string
		wantCat     string
		wantMissing int
	}{
		{name: "all ok", usage: fresh, wantObserve: true, wantIDs: []string{storageNewVolume}},
		{
			name: "containers timeout keeps previous containers", seed: true, usage: fresh,
			err:         &docker.StorageCollectionError{Parts: []docker.StoragePartError{timeout(docker.StoragePartContainers)}},
			wantObserve: true, wantIDs: []string{storageNewVolume, "old-container"}, wantCat: docker.StorageErrorTimeout, wantMissing: 1,
		},
		{
			name: "containers timeout without previous value", usage: fresh,
			err:         &docker.StorageCollectionError{Parts: []docker.StoragePartError{timeout(docker.StoragePartContainers)}},
			wantObserve: true, wantIDs: []string{storageNewVolume}, wantCat: docker.StorageErrorTimeout, wantMissing: 1,
		},
		{
			name: "all parts fail",
			err: &docker.StorageCollectionError{Parts: []docker.StoragePartError{
				timeout(docker.StoragePartImages), timeout(docker.StoragePartVolumes), timeout(docker.StoragePartBuildCache), timeout(docker.StoragePartContainers),
			}},
			wantIDs: []string{}, wantCat: docker.StorageErrorTimeout, wantMissing: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			system := NewSystem(SystemConfig{Docker: &storageSnapshotDaemon{}, Logger: slog.New(slog.DiscardHandler)})
			if tt.seed {
				system.storage = previous
			}

			system.applyStorage(time.Now().UTC(), tt.usage, tt.err, system.imageGeneration)
			got := readStorageSnapshot(t, system)

			ids := make([]string, 0, len(got.Entries))
			for _, entry := range got.Entries {
				ids = append(ids, entry.ID)
			}

			if (got.Freshness.ObservedAt != nil) != tt.wantObserve || !slices.Equal(ids, tt.wantIDs) {
				t.Fatalf("snapshot = %+v", got)
			}

			if got.Freshness.LastErrorCategory != tt.wantCat || len(got.Missing) != tt.wantMissing || got.Freshness.Complete != (tt.err == nil) {
				t.Fatalf("freshness = %+v missing = %v", got.Freshness, got.Missing)
			}
		})
	}
}

func TestStoragePreviewRequiresCompleteSnapshot(t *testing.T) {
	t.Parallel()

	now := time.Now()
	system := testSystem(t, stubDaemonQuerier{})
	system.storage = model.StorageUsage{
		Freshness:    model.CollectionFreshness{ObservedAt: &now, Complete: true},
		Applications: []model.ApplicationStorage{{Name: "preview-project"}},
		Cleanup:      &model.CleanupPreview{ProtectedImages: 3},
	}

	view := readStorageSnapshot(t, system)
	view.Applications[0].Name = "changed"
	view.Cleanup.ProtectedImages = 0

	if got := readStorageSnapshot(t, system); got.Applications[0].Name != "preview-project" || got.Cleanup.ProtectedImages != 3 {
		t.Fatal("caller changed cached storage")
	}

	system.storage.Missing = []string{"images"}

	if got := readStorageSnapshot(t, system); got.Cleanup != nil || len(got.Applications) > 0 {
		t.Fatal("partial snapshot exposed estimates")
	}

	system.storage.Missing = nil
	system.storage.Freshness.Stale = true

	if got := readStorageSnapshot(t, system); got.Cleanup != nil || len(got.Applications) > 0 {
		t.Fatal("stale snapshot exposed estimates")
	}
}

// A callback fixes the order of scan, mutation and publish without sleeps.
type overlappingStorageDaemon struct {
	*fakeImageEditor
	beforeReturn func()
}

func (d *overlappingStorageDaemon) StorageUsage(context.Context) (model.StorageUsage, error) {
	usage := model.StorageUsage{Cleanup: &model.CleanupPreview{DanglingImages: 1}}

	if d.beforeReturn != nil {
		d.beforeReturn()
	}

	return usage, nil
}

func TestStoragePreviewInvalidatedDuringRefresh(t *testing.T) {
	t.Parallel()

	for _, action := range []string{"prune", "delete", "tag", "untag"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()

			system, editor := newEditorSystem(t)
			daemon := &overlappingStorageDaemon{fakeImageEditor: editor}
			system.docker = daemon
			ctx := t.Context()
			system.refreshStorage(ctx)

			daemon.beforeReturn = func() {
				var err error

				switch action {
				case "prune":
					_, err = system.PruneImages(ctx)
				case "delete":
					_, err = system.DeleteImage(ctx, imgFree)
				case "tag":
					_, err = system.TagImage(ctx, imgFree, "project:next")
				case "untag":
					_, err = system.UntagImage(ctx, imgFree, tagFreeV1)
				}

				if err != nil {
					t.Fatal(err)
				}

				if readStorageSnapshot(t, system).Cleanup != nil {
					t.Error("image change left the previous preview visible")
				}
			}

			system.refreshStorage(ctx)

			if readStorageSnapshot(t, system).Cleanup != nil {
				t.Error("in-flight scan restored the previous preview")
			}

			daemon.beforeReturn = nil

			system.refreshStorage(ctx)

			if readStorageSnapshot(t, system).Cleanup == nil {
				t.Error("next complete scan did not restore the preview")
			}
		})
	}
}

func TestStoragePartialPreviewDependencies(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		missing     []string
		stale       bool
		wantCleanup bool
	}{
		{name: "only volumes", missing: []string{docker.StoragePartVolumes}, wantCleanup: true},
		{name: "stale", missing: []string{docker.StoragePartVolumes}, stale: true},
		{name: "missing containers", missing: []string{docker.StoragePartContainers}},
		{name: "missing cache", missing: []string{docker.StoragePartBuildCache}},
		{name: "missing images", missing: []string{docker.StoragePartImages}},
		{name: "mixed failures", missing: []string{docker.StoragePartVolumes, docker.StoragePartImages}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			system := testSystem(t, stubDaemonQuerier{})
			system.storage = model.StorageUsage{Cleanup: &model.CleanupPreview{CacheBytes: 900}, Entries: []model.StorageEntry{{Kind: storageKindVolume, ID: "old-volume"}}}
			usage := model.StorageUsage{
				Applications: []model.ApplicationStorage{{Name: "partial"}},
				Cleanup:      &model.CleanupPreview{CacheBytes: 42},
			}
			failure := &docker.StorageCollectionError{}

			for _, part := range tt.missing {
				failure.Parts = append(failure.Parts, docker.StoragePartError{Part: part, Err: context.DeadlineExceeded})
			}

			system.applyStorage(time.Now().UTC(), usage, failure, system.imageGeneration)
			system.storage.Freshness.Stale = tt.stale
			got := readStorageSnapshot(t, system)

			if got.Freshness.Complete || len(got.Entries) != 0 || (len(got.Applications) == 1) != tt.wantCleanup || (got.Cleanup != nil) != tt.wantCleanup || (got.Cleanup != nil && got.Cleanup.CacheBytes != 42) {
				t.Fatalf("partial snapshot = %+v", got)
			}
		})
	}
}

type progressiveDaemon struct {
	stubDaemonQuerier
	scans    atomic.Int32
	scanTime time.Duration
}

func (d *progressiveDaemon) ProgressiveStorageUsage(ctx context.Context, publish func(model.StorageUsage)) (model.StorageUsage, error) {
	d.scans.Add(1)

	publish(model.StorageUsage{
		Missing:      []string{docker.StoragePartVolumes},
		Applications: []model.ApplicationStorage{{Name: "orchard-storage", WritableBytes: 42}},
		Cleanup:      &model.CleanupPreview{CacheBytes: 7},
	})

	select {
	case <-ctx.Done():
		return model.StorageUsage{}, ctx.Err()
	case <-time.After(d.scanTime):
		return model.StorageUsage{
			Applications: []model.ApplicationStorage{{Name: "orchard-storage", WritableBytes: 42, VolumeBytes: 90}},
			Cleanup:      &model.CleanupPreview{CacheBytes: 7},
		}, nil
	}
}

func TestStorageRefreshPublishesProgressAndWaitsAfterSlowScan(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		daemon := &progressiveDaemon{scanTime: 390 * time.Second}
		system := testSystem(t, daemon)

		go system.runStorageRefresh(ctx, time.Minute)

		synctest.Wait()

		checkPendingScan(t, system)

		system.refreshStorage(ctx)
		time.Sleep(daemon.scanTime)
		synctest.Wait()

		first := readStorageSnapshot(t, system)
		if !first.Freshness.Complete || len(first.Applications) != 1 || first.Applications[0].VolumeBytes != 90 || daemon.scans.Load() != 1 {
			t.Fatalf("complete = %+v, calls = %d", first, daemon.scans.Load())
		}

		checkNextScan(t, system, daemon, first)
	})
}

func checkPendingScan(t *testing.T, system *System) {
	t.Helper()

	pending := readStorageSnapshot(t, system)
	if pending.Freshness.Complete || pending.Freshness.Stale || pending.Freshness.LastErrorCategory != "" ||
		pending.Freshness.ObservedAt == nil || pending.Cleanup == nil || len(pending.Applications) != 1 ||
		!slices.Equal(pending.Missing, []string{docker.StoragePartVolumes}) {
		t.Fatalf("pending = %+v", pending)
	}
}

func checkNextScan(t *testing.T, system *System, daemon *progressiveDaemon, first model.StorageUsage) {
	t.Helper()

	// The scan ends 43s before the 7m13s clock anchor. That is too little idle
	// time for the daemon, so the next scan waits for the 12m13s anchor.
	const idle = 343 * time.Second

	time.Sleep(idle - time.Second)
	synctest.Wait()

	if daemon.scans.Load() != 1 {
		t.Fatal("slow scan must leave the daemon idle before the next anchor")
	}

	time.Sleep(daemon.scanTime)
	synctest.Wait()

	prior := readStorageSnapshot(t, system)
	if !prior.Freshness.Complete || prior.Freshness.Stale || prior.Freshness.ObservedAt != first.Freshness.ObservedAt || daemon.scans.Load() != 2 {
		t.Fatalf("during second scan = %+v, calls = %d", prior, daemon.scans.Load())
	}

	system.invalidateImages()
	time.Sleep(time.Second)
	synctest.Wait()

	if next := readStorageSnapshot(t, system); !next.Freshness.Complete || next.Cleanup != nil || next.Freshness.ObservedAt == first.Freshness.ObservedAt || daemon.scans.Load() != 2 {
		t.Fatalf("second scan = %+v, calls = %d", next, daemon.scans.Load())
	}

	// This scan ends 210s before its next anchor, which is enough idle time.
	time.Sleep(209 * time.Second)
	synctest.Wait()

	if daemon.scans.Load() != 2 {
		t.Fatal("overdue tick triggered another scan before the next anchor")
	}

	time.Sleep(time.Second)
	synctest.Wait()

	if daemon.scans.Load() != 3 {
		t.Fatal("scan missed its clock anchor")
	}
}

func TestStorageProgressRejectsInvalidatedPreview(t *testing.T) {
	t.Parallel()

	system := testSystem(t, stubDaemonQuerier{})
	old := time.Now().Add(-time.Hour)
	system.storageMaxAge = time.Minute
	system.storage.Freshness = model.CollectionFreshness{ObservedAt: &old, Complete: true}
	generation := system.imageGeneration

	system.invalidateImages()
	system.publishStorageProgress(time.Now(), model.StorageUsage{
		Missing:      []string{docker.StoragePartVolumes},
		Applications: []model.ApplicationStorage{{Name: "new-project"}},
		Cleanup:      &model.CleanupPreview{CacheBytes: 42},
	}, generation)

	got := readStorageSnapshot(t, system)
	if got.Freshness.Stale || got.Cleanup != nil || len(got.Applications) != 1 {
		t.Fatalf("unexpected progress after mutation = %+v", got)
	}
}

func TestForgetImageClearsCleanupPreview(t *testing.T) {
	t.Parallel()

	system := testSystem(t, stubDaemonQuerier{})
	system.storage.Cleanup = &model.CleanupPreview{DanglingImages: 1}
	generation := system.imageGeneration

	system.forgetImage("sha256:removed")

	if system.storage.Cleanup != nil || system.imageGeneration == generation {
		t.Fatal("deleting an image must drop the cleanup preview that counted it")
	}
}
