package docker

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func storageByProject(entries []model.StorageEntry) []model.ApplicationStorage {
	projects := map[string]model.ApplicationStorage{}

	for _, entry := range entries {
		if entry.Project == "" {
			continue
		}

		app := projects[entry.Project]
		app.Name = entry.Project

		var size int64

		if entry.SizeBytes == nil {
			app.UnknownSizes++
		} else {
			size = *entry.SizeBytes
		}

		switch entry.Kind {
		case "container":
			app.Containers++
			app.WritableBytes += size
		case "volume":
			app.Volumes++
			app.VolumeBytes += size
		default:
			continue
		}

		projects[entry.Project] = app
	}

	result := make([]model.ApplicationStorage, 0, len(projects))
	for _, app := range projects {
		result = append(result, app)
	}

	slices.SortFunc(result, func(a, b model.ApplicationStorage) int {
		if order := cmp.Compare(b.WritableBytes+b.VolumeBytes, a.WritableBytes+a.VolumeBytes); order != 0 {
			return order
		}

		return strings.Compare(a.Name, b.Name)
	})

	return result
}

// The four daemon responses are sampled sequentially. Preserve references
// from both the image and container snapshots, including stopped slots.
func previewCleanup(usage types.DiskUsage, now time.Time) *model.CleanupPreview {
	preview := &model.CleanupPreview{CacheBudgetBytes: 10 << 30}
	referenced := map[string]bool{"": true}

	for _, c := range usage.Containers {
		if c != nil {
			referenced[c.ImageID] = true
		}
	}

	for _, img := range usage.Images {
		if img != nil {
			referenced[img.ParentID] = true
		}
	}

	for _, img := range usage.Images {
		if img == nil {
			continue
		}

		tags, digests := splitImageNames(img.RepoTags, img.RepoDigests)

		keep := img.Labels[keepImageLabel] == "true" || referenced[img.ID] || img.Containers != 0
		if keep || len(tags)+len(digests) > 0 {
			preview.ProtectedImages++

			continue
		}

		preview.DanglingImages++

		if img.SharedSize < 0 || img.SharedSize > img.Size {
			preview.UnknownSizes++

			continue
		}

		preview.DanglingBytes += img.Size - img.SharedSize
	}

	previewCache(preview, usage, now.Add(-24*time.Hour))

	return preview
}

func previewCache(preview *model.CleanupPreview, usage types.DiskUsage, cutoff time.Time) {
	for _, item := range usage.BuildCache {
		if item == nil {
			continue
		}

		if item.Size < 0 {
			preview.UnknownSizes++

			continue
		}

		preview.CacheBytes += item.Size
		if item.InUse || item.Shared || item.CreatedAt.IsZero() || item.CreatedAt.After(cutoff) {
			continue
		}

		if item.LastUsedAt == nil && item.UsageCount != 0 {
			continue
		}

		if item.LastUsedAt != nil && (item.LastUsedAt.IsZero() || item.LastUsedAt.After(cutoff)) {
			continue
		}

		preview.CacheReviewCount++
		preview.CacheReviewBytes += item.Size
	}
}
