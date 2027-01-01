package service

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

type sharedImageDaemon struct {
	storageSnapshotDaemon
	candidates  []docker.Image
	delay       time.Duration
	volumeDelay time.Duration
	disabled    bool
	joined      atomic.Int32
}

func (d *sharedImageDaemon) CanShareImages() bool { return !d.disabled }

func (d *sharedImageDaemon) StorageWithImages(
	ctx context.Context,
	publish func([]docker.Image),
	progress func(model.StorageUsage),
) (model.StorageUsage, error) {
	d.joined.Add(1)

	select {
	case <-time.After(d.delay):
	case <-ctx.Done():
		publish(nil)

		return model.StorageUsage{}, ctx.Err()
	}

	publish(d.candidates)
	partial := d.usage
	partial.Missing = []string{docker.StoragePartVolumes}
	progress(partial)
	time.Sleep(d.volumeDelay)

	return d.StorageUsage(ctx)
}

func TestSharedImageRefresh(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		images   []docker.Image
		disabled bool
		wantFull bool
	}{
		{name: "current tags and counts", images: []docker.Image{{ID: imgB}, {ID: imgA, Containers: 2}}},
		{name: "disabled", disabled: true, wantFull: true},
		{name: "missing proof", wantFull: true},
		{name: "missing image", images: []docker.Image{{ID: imgA}}, wantFull: true},
		{name: "duplicate", images: []docker.Image{{ID: imgA}, {ID: imgA}}, wantFull: true},
		{name: "same count new image", images: []docker.Image{{ID: imgA}, {ID: imgC}}, wantFull: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := &sharedImageDaemon{candidates: tt.images, disabled: tt.disabled}
			d.images = []docker.Image{{ID: imgA}, {ID: imgB}}

			s := testSystem(t, d)
			s.refreshStorage(t.Context())

			if d.imageCalls != 1 || d.joined.Load() != 0 {
				t.Fatal("cold start must use an independent inventory")
			}

			s.refreshStorage(t.Context())

			if (d.imageCalls == 2) != tt.wantFull || d.storageCalls != 2 || s.ImagesFreshness().Stale {
				t.Fatalf("image calls=%d storage calls=%d", d.imageCalls, d.storageCalls)
			}

			if !tt.wantFull && !s.cachedImage(imgA).InUse {
				t.Fatal("reused a cached container count")
			}
		})
	}
}

func TestSharedImagePeriodicReconciliation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := &sharedImageDaemon{candidates: []docker.Image{{ID: imgA}}}
		d.images = d.candidates

		s := testSystem(t, d)
		s.refreshStorage(t.Context())

		for range 11 {
			time.Sleep(5 * time.Minute)
			s.refreshStorage(t.Context())
		}

		if d.imageCalls != 2 || d.storageCalls != 12 || d.joined.Load() != 10 {
			t.Fatalf("expected full at start and 55m, got %d independent, %d shared", d.imageCalls, d.joined.Load())
		}
	})
}

func TestBusyLayerScanDoesNotStartSecondInventory(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := &sharedImageDaemon{candidates: []docker.Image{{ID: imgA}}, delay: 7 * time.Second}
		d.images = d.candidates

		s := testSystem(t, d)
		s.refreshStorage(t.Context())
		s.refreshStorage(t.Context())

		if d.imageCalls != 1 || d.joined.Load() != 1 || s.ImagesFreshness().Stale {
			t.Fatal("healthy slow layer scan started a duplicate image list")
		}
	})
}

func TestSlowLayersCannotBlockOrOverwriteInventory(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := &sharedImageDaemon{candidates: []docker.Image{{ID: imgA}}, delay: 49 * time.Second}
		d.images = []docker.Image{{ID: imgA}}

		s := testSystem(t, d)
		s.refreshStorage(t.Context())

		d.images = []docker.Image{{ID: imgB}}

		go s.refreshStorage(t.Context())

		time.Sleep(10 * time.Second)
		synctest.Wait()

		if d.imageCalls != 2 || s.ImagePage(model.ImageQuery{}).Images[0].ID != imgB {
			t.Fatal("slow layer scan blocked the independent image refresh")
		}

		time.Sleep(40 * time.Second)
		synctest.Wait()

		if d.storageCalls != 2 || s.ImagePage(model.ImageQuery{}).Images[0].ID != imgB {
			t.Fatal("late layer results replaced the fallback or skipped storage")
		}
	})
}

func TestEditDuringSharedInventory(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := &sharedImageDaemon{candidates: []docker.Image{{ID: imgA}}, delay: time.Second}
		d.images = d.candidates

		s := testSystem(t, d)
		s.refreshStorage(t.Context())

		go s.refreshStorage(t.Context())

		synctest.Wait()
		s.forgetImage(imgA)
		time.Sleep(2 * time.Second)
		synctest.Wait()

		if len(s.imageRefresh) != 1 || !s.ImagesFreshness().Stale || s.ImagePage(model.ImageQuery{}).Total != 0 {
			t.Fatal("removed image came back or urgent refresh was lost")
		}
	})
}

func TestSharedInventoryProgressPreservesEditInvalidation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := &sharedImageDaemon{candidates: []docker.Image{{ID: imgA}}, volumeDelay: time.Minute}
		d.images = d.candidates
		d.usage = model.StorageUsage{
			Cleanup:      &model.CleanupPreview{CacheBytes: 42},
			Applications: []model.ApplicationStorage{{Name: "example"}},
		}

		s := testSystem(t, d)
		s.refreshImages(t.Context())

		go s.refreshStorage(t.Context())

		synctest.Wait()

		partial := readStorageSnapshot(t, s)
		if partial.Freshness.Complete || partial.Cleanup == nil || len(partial.Applications) != 1 {
			t.Fatal("shared scan lost progress before the volume walk")
		}

		s.forgetImage(imgA)
		time.Sleep(time.Minute)
		synctest.Wait()

		final := readStorageSnapshot(t, s)
		if !final.Freshness.Complete || final.Cleanup != nil || len(final.Applications) != 1 {
			t.Fatal("completed volume walk restored a superseded cleanup preview")
		}
	})
}
