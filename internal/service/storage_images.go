package service

import (
	"context"
	"sync"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// A busy layer scan can take longer than a plain list. Avoid starting
// a duplicate walk at five seconds while keeping a separate, bounded
// five-second fallback. Interactive refreshes keep their original deadline.
const sharedImageWait = 10 * time.Second

type sharedStorageQuerier interface {
	CanShareImages() bool
	StorageWithImages(context.Context, func([]docker.Image), func(model.StorageUsage)) (model.StorageUsage, error)
}

// Keep cold starts, periodic reconciliation, degraded reads and edit refreshes
// on the independent all-image list. Only steady-state scans can share data.
func (s *System) refreshSharedStorage(ctx context.Context, started time.Time) bool {
	reader, ok := s.docker.(sharedStorageQuerier)
	if !ok || !reader.CanShareImages() || ctx.Err() != nil {
		return false
	}

	s.storageMu.Lock()

	observed := s.imagesFreshness.ObservedAt
	expired := observed == nil || (s.storageMaxAge > 0 && started.Sub(*observed) > s.storageMaxAge)
	needsFull := started.Sub(s.imageFullAt) >= 55*time.Minute || s.imagesFreshness.Stale || len(s.images) == 0

	if expired || needsFull || s.imageRead != nil {
		s.storageMu.Unlock()

		return false
	}

	done := make(chan struct{})
	s.imageRead = done
	generation := s.imageGeneration
	s.storageMu.Unlock()

	storageCtx, cancel := context.WithTimeout(ctx, storageRefreshTimeout)
	defer cancel()

	// The layer walk retains its full budget. If slow, the inventory gets
	// its own normal list without waiting for the storage deadline.
	var worker sync.WaitGroup

	candidates := make(chan []docker.Image, 1)

	worker.Go(func() {
		s.awaitInventory(ctx, done, candidates)
	})

	usage, err := reader.StorageWithImages(storageCtx, func(images []docker.Image) {
		candidates <- images
	}, func(partial model.StorageUsage) {
		s.publishStorageProgress(started, partial, generation)
	})

	worker.Wait()
	s.applyStorage(started, usage, err, generation)

	return true
}

func (s *System) awaitInventory(ctx context.Context, done chan struct{}, candidates <-chan []docker.Image) {
	started := time.Now()

	select {
	case images := <-candidates:
		if s.sameInventory(images) {
			s.publishImages(done, imageViews(images), nil, false)
			s.logger.Info("storage image inventory matched", "images", len(images),
				"duration_ms", time.Since(started).Milliseconds())

			return
		}
	case <-time.After(sharedImageWait):
	case <-ctx.Done():
	}

	s.storageMu.RLock()
	current := done == s.imageRead
	s.storageMu.RUnlock()

	if !current {
		close(done)

		return
	}

	if ctx.Err() != nil {
		s.publishImages(done, nil, ctx.Err(), true)

		return
	}

	s.logger.Info("storage image inventory fallback", "duration_ms", time.Since(started).Milliseconds())

	listCtx, cancel := context.WithTimeout(ctx, imageListTimeout)
	defer cancel()

	images, err := s.collectImages(listCtx)
	s.publishImages(done, images, err, true)
}

// A changed, duplicated or incomplete ID set always forces reconciliation.
// Tags, sizes and container references come from the new scan, never the cache.
func (s *System) sameInventory(images []docker.Image) bool {
	s.storageMu.RLock()
	defer s.storageMu.RUnlock()

	if len(images) == 0 || len(images) != len(s.images) {
		return false
	}

	ids := make(map[string]struct{}, len(images))
	for _, img := range s.images {
		ids[img.ID] = struct{}{}
	}

	for _, img := range images {
		if _, ok := ids[img.ID]; !ok {
			return false
		}

		delete(ids, img.ID)
	}

	return true
}
