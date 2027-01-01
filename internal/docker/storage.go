package docker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/api/types"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// Storage part names reported in StorageUsage.Missing and part errors.
const (
	StoragePartImages     = "images"
	StoragePartContainers = "containers"
	StoragePartVolumes    = "volumes"
	StoragePartBuildCache = "build_cache"
)

// Storage error categories exposed through collection freshness.
const (
	StorageErrorTimeout          = "timeout"
	StorageErrorPermissionDenied = "permission_denied"
	StorageErrorCollectionFailed = "collection_failed"
)

// Queueing counts toward each deadline. Volume walks on hosts with many
// mounts have their own longer deadline, after the lighter measurements.
const (
	StoragePartTimeout       = 50 * time.Second
	volumeTimeout            = 4 * time.Minute
	volumeRetryDelay         = 30 * time.Minute
	StorageCollectionTimeout = 3*StoragePartTimeout + volumeTimeout
)

type storagePart struct {
	name    string
	object  types.DiskUsageObject
	timeout time.Duration
}

// Separate physical image accounting from the volume walk with the
// paced container batches. Each part still gets its own full deadline.
var storageParts = []storagePart{
	{name: StoragePartImages, object: types.ImageObject, timeout: StoragePartTimeout},
	{name: StoragePartBuildCache, object: types.BuildCacheObject, timeout: StoragePartTimeout},
	{name: StoragePartContainers, object: types.ContainerObject, timeout: StoragePartTimeout},
	{name: StoragePartVolumes, object: types.VolumeObject, timeout: volumeTimeout},
}

// StoragePartError records why one disk usage part was not collected.
type StoragePartError struct {
	Part     string
	Duration time.Duration
	Err      error
}

func (e *StoragePartError) Error() string {
	return fmt.Sprintf("querying docker storage %s: %v", e.Part, e.Err)
}

func (e *StoragePartError) Unwrap() error { return e.Err }

// Category classifies the failure for operators and the UI.
func (e *StoragePartError) Category() string {
	return StorageErrorCategory(e.Err)
}

// StorageErrorCategory maps an error to timeout, permission_denied or
// collection_failed.
func StorageErrorCategory(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return StorageErrorTimeout
	case cerrdefs.IsPermissionDenied(err), cerrdefs.IsUnauthorized(err), errors.Is(err, fs.ErrPermission):
		return StorageErrorPermissionDenied
	default:
		return StorageErrorCollectionFailed
	}
}

// StorageCollectionError lists every part that failed in one collection.
type StorageCollectionError struct {
	Parts []StoragePartError
}

func (e *StorageCollectionError) Error() string {
	messages := make([]string, 0, len(e.Parts))
	for i := range e.Parts {
		messages = append(messages, e.Parts[i].Error())
	}

	return strings.Join(messages, "; ")
}

type diskUsageAPI interface {
	DiskUsage(ctx context.Context, options types.DiskUsageOptions) (types.DiskUsage, error)
}

// SetCacheBudget sets the advisory per-host budget before polling starts.
// Nonpositive values use the default. No daemon policy is modified.
func (c *Client) SetCacheBudget(bytes int64) {
	c.cacheBudgetBytes = bytes
}

// StorageUsage queries the daemon one part at a time, each with its own
// deadline, so a slow part cannot discard the parts that succeeded. Missing
// names the parts not collected; the error is a *StorageCollectionError.
func (c *Client) StorageUsage(ctx context.Context) (model.StorageUsage, error) {
	return c.ProgressiveStorageUsage(ctx, nil)
}

// ProgressiveStorageUsage also publishes an independent snapshot immediately
// before a potentially slow volume walk. The callback runs synchronously.
func (c *Client) ProgressiveStorageUsage(ctx context.Context, publish func(model.StorageUsage)) (model.StorageUsage, error) {
	return c.collectStorageParts(ctx, pacedStorage{storageEngine: c.cli}, volumeTimeout, publish)
}

func (c *Client) storageSummary(usage types.DiskUsage) model.StorageUsage {
	result := summarizeStorage(usage)
	if c.cacheBudgetBytes > 0 {
		result.Cleanup.CacheBudgetBytes = c.cacheBudgetBytes
	}

	return result
}

// queryStoragePart skips a costly volume walk after a daemon timeout. A
// skipped request never consumes a guard permit or counts as another failure.
func (c *Client) queryStoragePart(ctx context.Context, api diskUsageAPI, part storagePart, limit time.Duration, beforeVolume func()) (types.DiskUsage, error) {
	if err := ctx.Err(); err != nil {
		return types.DiskUsage{}, err
	}

	if part.object == types.VolumeObject {
		if retryAt := c.volumeRetryAt.Load(); retryAt != nil && time.Now().Before(*retryAt) {
			return types.DiskUsage{}, fmt.Errorf("volume scan deferred after prior timeout: %w", context.DeadlineExceeded)
		}

		beforeVolume()
	}

	return guardedCall(ctx, c.storageGuard, min(limit, part.timeout), func(callCtx context.Context) (types.DiskUsage, error) {
		usage, err := api.DiskUsage(callCtx, types.DiskUsageOptions{Types: []types.DiskUsageObject{part.object}})
		if part.object == types.VolumeObject && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			retryAt := time.Now().Add(volumeRetryDelay)
			c.volumeRetryAt.Store(&retryAt)
		}

		return usage, err
	})
}

func (c *Client) collectStorageParts(ctx context.Context, api diskUsageAPI, limit time.Duration, publish func(model.StorageUsage)) (model.StorageUsage, error) {
	var failures []StoragePartError

	combined := types.DiskUsage{LayersSize: -1}
	missing := []string{}

	beforeVolume := func() {
		if len(failures) == 0 && publish != nil {
			partial := c.storageSummary(combined)
			partial.Missing = []string{StoragePartVolumes}
			publish(partial)
		}
	}

	inventory, shared := api.(*inventoryStorage)
	for i, part := range storageParts {
		// A shared inventory replaces the preceding list, so the first
		// accounting call can start immediately. Keep all later gaps.
		share := shared && part.object == types.ImageObject
		if !share {
			waitStorageGap(ctx, remainingStorageBudget(storageParts[i:], limit))
		}

		started := time.Now()

		usage, err := c.queryStoragePart(ctx, api, part, limit, beforeVolume)
		if share {
			inventory.observe(usage, err)
		}

		if err != nil {
			failures = append(failures, StoragePartError{Part: part.name, Duration: time.Since(started), Err: err})
			missing = append(missing, part.name)

			continue
		}

		switch part.object {
		case types.ImageObject:
			combined.LayersSize = usage.LayersSize
			combined.Images = usage.Images
		case types.ContainerObject:
			combined.Containers = usage.Containers
		case types.VolumeObject:
			combined.Volumes = usage.Volumes
		case types.BuildCacheObject:
			combined.BuildCache = usage.BuildCache
		}
	}

	result := c.storageSummary(combined)
	result.Missing = missing
	if len(failures) > 0 {
		// Without volumes, project totals include only current writable layers.
		if !slices.Equal(missing, []string{StoragePartVolumes}) {
			result.Cleanup = nil
			result.Applications = []model.ApplicationStorage{}
		}

		return result, &StorageCollectionError{Parts: failures}
	}

	return result, nil
}

// The image inventory immediately precedes this scan. Give Docker a short
// break after it and between each accounting call, outside the storage permit.
// Spend only refresh headroom, reserving every remaining part's full timeout.
func waitStorageGap(ctx context.Context, remaining time.Duration) {
	const gap = 2 * time.Second

	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) < remaining+gap+time.Second {
		return
	}

	select {
	case <-ctx.Done():
	case <-time.After(gap):
	}
}

// remainingStorageBudget totals the full deadlines still owed to parts.
func remainingStorageBudget(parts []storagePart, limit time.Duration) time.Duration {
	var total time.Duration
	for _, part := range parts {
		total += min(limit, part.timeout)
	}

	return total
}

func knownSize(size int64) *int64 {
	if size < 0 {
		return nil
	}

	return &size
}

func summarizeStorage(usage types.DiskUsage) model.StorageUsage {
	rows := len(usage.Containers) + len(usage.Volumes) + len(usage.BuildCache)
	result := model.StorageUsage{
		SampledAt:        time.Now().UTC(),
		ImageLayersBytes: knownSize(usage.LayersSize),
		Entries:          make([]model.StorageEntry, 0, rows),
	}

	for _, item := range usage.Containers {
		if item == nil {
			continue
		}

		result.Entries = append(result.Entries, model.StorageEntry{
			ID: item.ID, Name: strings.Join(item.Names, ", "), Kind: "container",
			SizeBytes: knownSize(item.SizeRw), Status: item.State,
			Project: boundedEventField(item.Labels[LabelComposeProject], 128),
		})
	}

	for _, item := range usage.Volumes {
		if item == nil {
			continue
		}

		entry := model.StorageEntry{
			ID: item.Name, Name: item.Name, Kind: "volume", Status: "references unknown",
			Project: boundedEventField(item.Labels[LabelComposeProject], 128),
		}
		if item.UsageData != nil {
			entry.SizeBytes = knownSize(item.UsageData.Size)
			switch {
			case item.UsageData.RefCount > 0:
				entry.Status = "referenced"
			case item.UsageData.RefCount == 0:
				entry.Status = "unreferenced; may contain persistent data"
			}
		}

		result.Entries = append(result.Entries, entry)
	}

	for _, item := range usage.BuildCache {
		if item == nil {
			continue
		}

		status := "unused"
		if item.InUse {
			status = "in use"
		}

		if item.Shared {
			status += "; shared with images"
		}

		result.Entries = append(result.Entries, model.StorageEntry{ID: item.ID, Name: item.ID, Kind: "build cache", SizeBytes: knownSize(item.Size), Status: status})
	}

	result.Applications = storageByProject(result.Entries)
	result.Cleanup = previewCleanup(usage, result.SampledAt)
	slices.SortStableFunc(result.Entries, compareStorageEntries)

	return result
}

func compareStorageEntries(a, b model.StorageEntry) int {
	if a.SizeBytes == nil {
		if b.SizeBytes == nil {
			return strings.Compare(a.ID, b.ID)
		}

		return 1
	}

	if b.SizeBytes == nil {
		return -1
	}

	switch {
	case *a.SizeBytes > *b.SizeBytes:
		return -1
	case *a.SizeBytes < *b.SizeBytes:
		return 1
	default:
		return strings.Compare(a.ID, b.ID)
	}
}
