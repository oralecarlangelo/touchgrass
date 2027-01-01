package docker

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"
)

// fakeDiskUsage answers per-part queries; parts in block wait for the deadline.
type fakeDiskUsage struct {
	block map[types.DiskUsageObject]bool
	fail  map[types.DiskUsageObject]error
	calls []types.DiskUsageObject
}

func (f *fakeDiskUsage) DiskUsage(ctx context.Context, options types.DiskUsageOptions) (types.DiskUsage, error) {
	if len(options.Types) != 1 {
		return types.DiskUsage{}, errors.New("expected exactly one part per call")
	}

	object := options.Types[0]
	f.calls = append(f.calls, object)

	if f.block[object] {
		<-ctx.Done()

		return types.DiskUsage{}, ctx.Err()
	}

	if err := f.fail[object]; err != nil {
		return types.DiskUsage{}, err
	}

	switch object {
	case types.ImageObject:
		return types.DiskUsage{LayersSize: 500}, nil
	case types.ContainerObject:
		return types.DiskUsage{Containers: []*container.Summary{{ID: "web", SizeRw: 10}}}, nil
	case types.VolumeObject:
		return types.DiskUsage{Volumes: []*volume.Volume{{Name: "data", UsageData: &volume.UsageData{Size: 90, RefCount: 1}}}}, nil
	case types.BuildCacheObject:
		return types.DiskUsage{BuildCache: []*build.CacheRecord{{ID: "cache", Size: 30}}}, nil
	default:
		return types.DiskUsage{}, errors.New("unknown part")
	}
}

func TestCollectStorageParts(t *testing.T) {
	t.Parallel()

	allObjects := map[types.DiskUsageObject]bool{types.ImageObject: true, types.ContainerObject: true, types.VolumeObject: true, types.BuildCacheObject: true}

	tests := []struct {
		name         string
		api          *fakeDiskUsage
		wantMissing  []string
		wantEntries  int
		wantLayers   bool
		wantCategory string
	}{
		{name: "all parts ok", api: &fakeDiskUsage{}, wantMissing: []string{}, wantEntries: 3, wantLayers: true},
		{
			name:         "containers time out",
			api:          &fakeDiskUsage{block: map[types.DiskUsageObject]bool{types.ContainerObject: true}},
			wantMissing:  []string{StoragePartContainers},
			wantEntries:  2,
			wantLayers:   true,
			wantCategory: StorageErrorTimeout,
		},
		{
			name:         "all parts fail",
			api:          &fakeDiskUsage{block: allObjects},
			wantMissing:  []string{StoragePartImages, StoragePartBuildCache, StoragePartContainers, StoragePartVolumes},
			wantCategory: StorageErrorTimeout,
		},
		{
			name:         "other daemon error",
			api:          &fakeDiskUsage{fail: map[types.DiskUsageObject]error{types.VolumeObject: errors.New("daemon exploded")}},
			wantMissing:  []string{StoragePartVolumes},
			wantEntries:  2,
			wantLayers:   true,
			wantCategory: StorageErrorCollectionFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			guard := newRequestGuard(requestGuardConfig{MaxConcurrent: 1, FailureLimit: 10})

			got, err := collectStorageParts(t.Context(), guard, tt.api, 20*time.Millisecond)

			wantCalls := []types.DiskUsageObject{
				types.ImageObject, types.BuildCacheObject, types.ContainerObject, types.VolumeObject,
			}
			if !slices.Equal(tt.api.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", tt.api.calls, wantCalls)
			}

			if !slices.Equal(got.Missing, tt.wantMissing) {
				t.Fatalf("missing = %v, want %v", got.Missing, tt.wantMissing)
			}

			if len(got.Entries) != tt.wantEntries || (got.ImageLayersBytes != nil) != tt.wantLayers {
				t.Fatalf("usage = %+v", got)
			}

			checkStoragePartErrors(t, err, tt.wantMissing, tt.wantCategory)
		})
	}
}

func checkStoragePartErrors(t *testing.T, err error, missing []string, category string) {
	t.Helper()

	if len(missing) == 0 {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		return
	}

	var collection *StorageCollectionError
	if !errors.As(err, &collection) || len(collection.Parts) != len(missing) {
		t.Fatalf("error = %v, want one part error per missing part", err)
	}

	for i := range collection.Parts {
		if collection.Parts[i].Category() != category {
			t.Fatalf("category = %q, want %q", collection.Parts[i].Category(), category)
		}
	}
}

func TestStorageErrorCategoryPermission(t *testing.T) {
	t.Parallel()

	if got := StorageErrorCategory(forbiddenError{}); got != StorageErrorPermissionDenied {
		t.Fatalf("category = %q", got)
	}
}

type forbiddenError struct{}

func (forbiddenError) Error() string { return "forbidden" }
func (forbiddenError) Forbidden()    {}
