package docker

import (
	"slices"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/volume"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestStorageByApplication(t *testing.T) {
	t.Parallel()

	orchard := map[string]string{LabelComposeProject: "orchard"}
	news := map[string]string{LabelComposeProject: "news"}
	got := summarizeStorage(types.DiskUsage{
		Containers: []*container.Summary{
			{ID: "worker", Labels: orchard, SizeRw: 5},
			{ID: "server", Labels: orchard, SizeRw: 30},
			{ID: "cms", Labels: news, SizeRw: 88},
			{ID: "external", SizeRw: 900},
			{ID: "bad", Labels: map[string]string{LabelComposeProject: "bad\nlabel"}, SizeRw: 100},
		},
		Volumes: []*volume.Volume{
			{Name: "data", Labels: orchard, UsageData: &volume.UsageData{Size: 80}},
			{Name: "remote", Labels: news},
			{Name: "external", UsageData: &volume.UsageData{Size: 500}},
		},
	})

	want := []model.ApplicationStorage{
		{Name: "orchard", Containers: 2, Volumes: 1, WritableBytes: 35, VolumeBytes: 80},
		{Name: "news", Containers: 1, Volumes: 1, WritableBytes: 88, UnknownSizes: 1},
	}
	if !slices.Equal(got.Applications, want) {
		t.Fatalf("applications = %+v, want %+v", got.Applications, want)
	}
}

func TestStorageImagePreview(t *testing.T) {
	t.Parallel()

	got := summarizeStorage(types.DiskUsage{
		Images: []*image.Summary{
			{ID: "running", Containers: 1},
			{ID: "unknown", Containers: -1},
			{ID: "stopped"},
			{ID: "tagged", RepoTags: []string{"orchard:rollback-a"}},
			{ID: "pinned", RepoDigests: []string{digestRef}},
			{ID: "parent"},
			{ID: "retained", Labels: map[string]string{"touchgrass.keep": "true"}},
			{ID: "child", ParentID: "parent", RepoTags: []string{"<none>:<none>"}, Size: 100, SharedSize: 30},
			{ID: "missing", Size: 10, SharedSize: -1},
		},
		Containers: []*container.Summary{{ID: "old", ImageID: "stopped", State: container.StateExited}},
	})
	if got.Cleanup == nil || got.Cleanup.ProtectedImages != 7 || got.Cleanup.DanglingImages != 2 ||
		got.Cleanup.DanglingBytes != 70 || got.Cleanup.UnknownSizes != 1 {
		t.Fatalf("image retention = %+v", got.Cleanup)
	}
}

func TestCachePreviewExcludesUnknownRecentSharedAndActiveBuilds(t *testing.T) {
	t.Parallel()

	old := time.Now().Add(-48 * time.Hour)
	recent := time.Now().Add(-time.Hour)

	got := summarizeStorage(types.DiskUsage{
		BuildCache: []*build.CacheRecord{
			{ID: "active", InUse: true, Size: 10, CreatedAt: old},
			{ID: "shared", Shared: true, Size: 20, CreatedAt: old},
			{ID: "recent", Size: 30, CreatedAt: old, LastUsedAt: &recent},
			{ID: "no-date", Size: 40},
			{ID: "unknown", Size: -1, CreatedAt: old},
			{ID: "idle", Size: 50, CreatedAt: old},
			{ID: "missing-use-time", Size: 2, CreatedAt: old, UsageCount: 2},
		},
	})
	if got.Cleanup == nil || got.Cleanup.CacheReviewCount != 1 || got.Cleanup.CacheReviewBytes != 50 ||
		got.Cleanup.CacheBytes != 152 || got.Cleanup.CacheBudgetBytes != 10<<30 || got.Cleanup.UnknownSizes != 1 {
		t.Fatalf("build cache = %+v", got.Cleanup)
	}
}
