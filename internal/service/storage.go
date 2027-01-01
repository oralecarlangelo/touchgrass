package service

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const storageCollectionFailed = "collection_failed"

const (
	imageListTimeout      = 5 * time.Second
	storageRefreshTimeout = docker.StorageCollectionTimeout + 10*time.Second
	// A slow volume walk can end just before the next clock anchor. Give the
	// daemon this much idle time, or wait for the following anchor.
	storageMinIdle = time.Minute
)

type storageQuerier interface {
	StorageUsage(context.Context) (model.StorageUsage, error)
}

type progressiveStorageQuerier interface {
	ProgressiveStorageUsage(context.Context, func(model.StorageUsage)) (model.StorageUsage, error)
}

// StorageUsage returns storage accounting when supported by the daemon adapter.
func (s *System) StorageUsage(context.Context) (model.StorageUsage, error) {
	s.storageMu.RLock()
	usage := s.storage
	if usage.Cleanup != nil {
		preview := *usage.Cleanup
		usage.Cleanup = &preview
	}

	usage.Applications = append([]model.ApplicationStorage{}, usage.Applications...)
	usage.Entries = append([]model.StorageEntry{}, usage.Entries...)
	usage.Missing = append([]string{}, usage.Missing...)
	maxAge := s.storageMaxAge
	s.storageMu.RUnlock()

	if usage.Freshness.ObservedAt != nil && maxAge > 0 && time.Since(*usage.Freshness.ObservedAt) > maxAge {
		usage.Freshness.Stale = true
		usage.Freshness.LastErrorCategory = "stale"
	}

	complete := usage.Freshness.Complete && len(usage.Missing) == 0
	onlyVolumesMissing := slices.Equal(usage.Missing, []string{docker.StoragePartVolumes})

	if usage.Freshness.Stale || usage.Freshness.ObservedAt == nil || (!complete && !onlyVolumesMissing) {
		usage.Applications = []model.ApplicationStorage{}
		usage.Cleanup = nil
	}

	return usage, nil
}

func (s *System) collectStorage(ctx context.Context, publish func(model.StorageUsage)) (model.StorageUsage, error) {
	if reader, ok := s.docker.(progressiveStorageQuerier); ok {
		return reader.ProgressiveStorageUsage(ctx, publish)
	}

	reader, ok := s.docker.(storageQuerier)
	if !ok {
		return model.StorageUsage{}, errors.New("docker storage accounting unavailable")
	}

	return reader.StorageUsage(ctx)
}

func (s *System) runStorageRefresh(ctx context.Context, interval time.Duration) {
	if interval < 5*time.Minute {
		interval = 5 * time.Minute
	}

	s.storageMu.Lock()
	// A full sample is dated at scan start and stays in place while the
	// next scan runs. Allow for both scans and the idle interval between.
	s.storageMaxAge = max(2*interval, interval+storageMinIdle+2*(storageRefreshTimeout+imageListTimeout))
	s.storageMu.Unlock()
	s.refreshStorage(ctx)

	// Keep the cold snapshot immediate. Anchor subsequent scans to the
	// clock so startup duration cannot push them onto cron boundaries.
	timer := time.NewTimer(nextStorageDelay(time.Now(), interval))
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.refreshStorage(ctx)
			timer.Reset(nextStorageDelay(time.Now(), interval))
		case <-s.imageRefresh:
			s.refreshImages(ctx)
		}
	}
}

func nextStorageDelay(now time.Time, interval time.Duration) time.Duration {
	// A normal cycle needs ~23s of pacing before the final volume walk.
	// Leave room for daemon time on both sides of the minute boundary.
	const phase = 2*time.Minute + 13*time.Second

	anchor := now.UTC().Add(-phase).Truncate(interval).Add(phase)

	delay := interval - now.Sub(anchor)
	if delay < storageMinIdle {
		delay += interval
	}

	return delay
}

func (s *System) refreshImages(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}

	imagesCtx, cancel := context.WithTimeout(ctx, imageListTimeout)
	defer cancel()

	s.storageMu.Lock()
	if active := s.imageRead; active != nil {
		s.storageMu.Unlock()

		select {
		case <-active:
		case <-imagesCtx.Done():
		}

		return
	}

	done := make(chan struct{})
	s.imageRead = done
	s.storageMu.Unlock()

	images, err := s.collectImages(imagesCtx)
	s.publishImages(done, images, err, true)
}

func (s *System) publishImages(done chan struct{}, images []model.ImageView, err error, full bool) {
	defer close(done)

	observedAt := time.Now().UTC()

	s.storageMu.Lock()
	defer s.storageMu.Unlock()

	// An edit invalidates a running list, even if the new list finishes first.
	if done != s.imageRead {
		return
	}

	s.imageRead = nil

	if err != nil {
		s.logger.Warn("image cache refresh degraded", "error", err)
		s.imagesFreshness.Stale = true
		s.imagesFreshness.LastErrorCategory = storageCollectionFailed

		return
	}

	// Any queued edit predates this successful list. A failed list leaves
	// the signal available for the storage worker to retry.
	select {
	case <-s.imageRefresh:
	default:
	}

	if full {
		s.imageFullAt = observedAt
	}

	s.images = images
	s.imagesFreshness = model.CollectionFreshness{ObservedAt: &observedAt, Complete: true}
}

func (s *System) refreshStorage(ctx context.Context) {
	if !s.storageRefreshMu.TryLock() {
		return
	}
	defer s.storageRefreshMu.Unlock()

	observedAt := time.Now().UTC()
	if s.refreshSharedStorage(ctx, observedAt) {
		return
	}

	s.refreshImages(ctx)

	s.storageMu.RLock()
	generation := s.imageGeneration
	s.storageMu.RUnlock()

	storageCtx, cancelStorage := context.WithTimeout(ctx, storageRefreshTimeout)
	usage, storageErr := s.collectStorage(storageCtx, func(partial model.StorageUsage) {
		s.publishStorageProgress(observedAt, partial, generation)
	})

	cancelStorage()
	s.applyStorage(observedAt, usage, storageErr, generation)
}

// Keep a valid complete inventory visible until the new scan finishes.
func (s *System) publishStorageProgress(observedAt time.Time, usage model.StorageUsage, generation uint64) {
	s.storageMu.Lock()
	defer s.storageMu.Unlock()

	prior := s.storage.Freshness
	if prior.Complete && !prior.Stale && prior.ObservedAt != nil && (s.storageMaxAge <= 0 || time.Since(*prior.ObservedAt) <= s.storageMaxAge) {
		return
	}

	if generation != s.imageGeneration {
		usage.Cleanup = nil
	}

	usage.Freshness = model.CollectionFreshness{ObservedAt: &observedAt}
	s.storage = usage
}

func (s *System) applyStorage(observedAt time.Time, usage model.StorageUsage, storageErr error, generation uint64) {
	failed := s.logStorageFailures(storageErr)

	s.storageMu.Lock()
	defer s.storageMu.Unlock()

	if generation != s.imageGeneration {
		usage.Cleanup = nil
	}

	if storageErr == nil {
		usage.Missing = []string{}
		usage.Freshness = model.CollectionFreshness{ObservedAt: &observedAt, Complete: true}
		s.storage = usage

		return
	}

	missing, category := storageFailureSummary(failed)
	if len(failed) == 0 || len(missing) == len(storagePartNames) {
		s.storage.Freshness.Stale = true
		s.storage.Freshness.Complete = false
		s.storage.Freshness.LastErrorCategory = category
		s.storage.Missing = missing

		return
	}

	usage.Entries = mergeStorageEntries(usage.Entries, s.storage.Entries, missing)
	if usage.ImageLayersBytes == nil && slices.Contains(missing, docker.StoragePartImages) {
		usage.ImageLayersBytes = s.storage.ImageLayersBytes
	}

	usage.Missing = missing
	usage.Freshness = model.CollectionFreshness{ObservedAt: &observedAt, LastErrorCategory: category}
	s.storage = usage
}

// logStorageFailures logs one warning per failed part and returns them.
func (s *System) logStorageFailures(err error) []docker.StoragePartError {
	if err == nil {
		return nil
	}

	var collection *docker.StorageCollectionError
	if !errors.As(err, &collection) {
		s.logger.Warn("storage cache refresh degraded", "error", err, "category", docker.StorageErrorCategory(err))

		return nil
	}

	for i := range collection.Parts {
		part := &collection.Parts[i]
		s.logger.Warn("storage part refresh degraded",
			"part", part.Part,
			"duration_ms", part.Duration.Milliseconds(),
			"category", part.Category(),
			"error", part.Err)
	}

	return collection.Parts
}

var storagePartNames = []string{docker.StoragePartImages, docker.StoragePartContainers, docker.StoragePartVolumes, docker.StoragePartBuildCache}

// Omit volumes so that a partial project snapshot never includes old sizes.
var storagePartKinds = map[string]string{
	docker.StoragePartContainers: "container",
	docker.StoragePartBuildCache: "build cache",
}

// storageFailureSummary prefers timeout, then permission_denied, so the most
// actionable cause is reported when parts fail differently.
func storageFailureSummary(failed []docker.StoragePartError) ([]string, string) {
	if len(failed) == 0 {
		return slices.Clone(storagePartNames), storageCollectionFailed
	}

	missing := make([]string, 0, len(failed))
	category := storageCollectionFailed

	for i := range failed {
		missing = append(missing, failed[i].Part)

		switch failed[i].Category() {
		case docker.StorageErrorTimeout:
			category = docker.StorageErrorTimeout
		case docker.StorageErrorPermissionDenied:
			if category != docker.StorageErrorTimeout {
				category = docker.StorageErrorPermissionDenied
			}
		}
	}

	return missing, category
}

// mergeStorageEntries carries the previous good entries for parts that
// failed this time, keeping largest-first order.
func mergeStorageEntries(fresh, previous []model.StorageEntry, missing []string) []model.StorageEntry {
	merged := append([]model.StorageEntry{}, fresh...)

	for _, part := range missing {
		kind, ok := storagePartKinds[part]
		if !ok {
			continue
		}

		for _, entry := range previous {
			if entry.Kind == kind {
				merged = append(merged, entry)
			}
		}
	}

	slices.SortStableFunc(merged, compareStorageEntrySize)

	return merged
}

func compareStorageEntrySize(a, b model.StorageEntry) int {
	switch {
	case a.SizeBytes == nil && b.SizeBytes == nil:
		return strings.Compare(a.ID, b.ID)
	case a.SizeBytes == nil:
		return 1
	case b.SizeBytes == nil:
		return -1
	case *a.SizeBytes != *b.SizeBytes:
		return cmp.Compare(*b.SizeBytes, *a.SizeBytes)
	default:
		return strings.Compare(a.ID, b.ID)
	}
}
