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

// Volume walks on hosts with many mounts need a longer deadline. Queueing
// counts toward each deadline, keeping four sequential calls below five minutes.
const (
	StoragePartTimeout       = 50 * time.Second
	volumeTimeoutFactor      = 2
	StorageCollectionTimeout = (3 + volumeTimeoutFactor) * StoragePartTimeout
)

type storagePart struct {
	name   string
	object types.DiskUsageObject
}

// Container sizes are the slowest part on busy hosts, so they run last and
// cannot starve the cheaper parts of their budget.
var storageParts = []storagePart{
	{name: StoragePartImages, object: types.ImageObject},
	{name: StoragePartVolumes, object: types.VolumeObject},
	{name: StoragePartBuildCache, object: types.BuildCacheObject},
	{name: StoragePartContainers, object: types.ContainerObject},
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
	usage, err := collectStorageParts(ctx, c.storageGuard, c.cli, StoragePartTimeout)
	if usage.Cleanup != nil && c.cacheBudgetBytes > 0 {
		usage.Cleanup.CacheBudgetBytes = c.cacheBudgetBytes
	}

	return usage, err
}

func collectStorageParts(ctx context.Context, guard *requestGuard, api diskUsageAPI, timeout time.Duration) (model.StorageUsage, error) {
	var (
		combined types.DiskUsage
		failures []StoragePartError
	)

	missing := []string{}
	haveLayers := false

	for _, part := range storageParts {
		started := time.Now()

		budget := timeout
		if part.object == types.VolumeObject {
			budget *= volumeTimeoutFactor
		}

		usage, err := guardedCall(ctx, guard, budget,
			func(callCtx context.Context) (types.DiskUsage, error) {
				return api.DiskUsage(callCtx, types.DiskUsageOptions{Types: []types.DiskUsageObject{part.object}})
			})
		if err != nil {
			failures = append(failures, StoragePartError{Part: part.name, Duration: time.Since(started), Err: err})
			missing = append(missing, part.name)

			continue
		}

		switch part.object {
		case types.ImageObject:
			combined.LayersSize = usage.LayersSize
			combined.Images = usage.Images
			haveLayers = true
		case types.ContainerObject:
			combined.Containers = usage.Containers
		case types.VolumeObject:
			combined.Volumes = usage.Volumes
		case types.BuildCacheObject:
			combined.BuildCache = usage.BuildCache
		}
	}

	result := summarizeStorage(combined)
	if !haveLayers {
		result.ImageLayersBytes = nil
	}

	result.Missing = missing
	if len(failures) > 0 {
		// Cleanup uses only current image, container and build cache records.
		if !slices.Equal(missing, []string{StoragePartVolumes}) {
			result.Cleanup = nil
		}

		result.Applications = []model.ApplicationStorage{}

		return result, &StorageCollectionError{Parts: failures}
	}

	return result, nil
}

func knownSize(size int64) *int64 {
	if size < 0 {
		return nil
	}

	return &size
}

func summarizeStorage(usage types.DiskUsage) model.StorageUsage {
	result := model.StorageUsage{SampledAt: time.Now().UTC(), ImageLayersBytes: knownSize(usage.LayersSize), Entries: []model.StorageEntry{}}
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
