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

// Allow 250 s for the four sequential requests plus headroom. Including
// the 5 s image list, the cycle stays under the 5 min minimum interval.
const storageRefreshTimeout = docker.StorageCollectionTimeout + 10*time.Second

type storageQuerier interface {
	StorageUsage(context.Context) (model.StorageUsage, error)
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

	if usage.Freshness.Stale || !usage.Freshness.Complete || len(usage.Missing) > 0 {
		usage.Applications = []model.ApplicationStorage{}

		if usage.Freshness.Stale || usage.Freshness.ObservedAt == nil || !slices.Equal(usage.Missing, []string{docker.StoragePartVolumes}) {
			usage.Cleanup = nil
		}
	}

	return usage, nil
}

func (s *System) collectStorage(ctx context.Context) (model.StorageUsage, error) {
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
	s.storageMaxAge = 2 * interval
	s.storageMu.Unlock()
	s.refreshStorage(ctx)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.refreshStorage(ctx)
		case <-s.imageRefresh:
			s.refreshImages(ctx)
		}
	}
}

func (s *System) refreshImages(ctx context.Context) {
	imagesCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	images, err := s.collectImages(imagesCtx)
	observedAt := time.Now().UTC()

	s.storageMu.Lock()
	defer s.storageMu.Unlock()

	if err != nil {
		s.imagesFreshness.Stale = true
		s.imagesFreshness.LastErrorCategory = storageCollectionFailed

		return
	}

	s.images = images
	s.imagesFreshness = model.CollectionFreshness{ObservedAt: &observedAt, Complete: true}
}

func (s *System) refreshStorage(ctx context.Context) {
	s.storageRefreshMu.Lock()
	defer s.storageRefreshMu.Unlock()

	observedAt := time.Now().UTC()
	imagesCtx, cancelImages := context.WithTimeout(ctx, 5*time.Second)
	images, imagesErr := s.collectImages(imagesCtx)

	cancelImages()

	if imagesErr == nil {
		s.storageMu.Lock()
		s.images = images
		s.imagesFreshness = model.CollectionFreshness{ObservedAt: &observedAt, Complete: true}
		s.storageMu.Unlock()
	} else {
		s.storageMu.Lock()
		s.imagesFreshness.Stale = true
		s.imagesFreshness.LastErrorCategory = storageCollectionFailed
		s.storageMu.Unlock()
		s.logger.Warn("image cache refresh degraded", "error", imagesErr)
	}

	s.storageMu.RLock()
	generation := s.imageGeneration
	s.storageMu.RUnlock()

	// Each of the four storage parts has its own daemon deadline; this outer
	// bound only adds headroom and stays well under the 5 min refresh floor.
	storageCtx, cancelStorage := context.WithTimeout(ctx, storageRefreshTimeout)
	usage, storageErr := s.collectStorage(storageCtx)

	cancelStorage()
	s.applyStorage(observedAt, usage, storageErr, generation)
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

var storagePartKinds = map[string]string{
	docker.StoragePartContainers: "container",
	docker.StoragePartVolumes:    "volume",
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
