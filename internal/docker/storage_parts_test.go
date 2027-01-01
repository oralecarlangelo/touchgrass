package docker

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/volume"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// fakeDiskUsage answers per-part queries; parts in block wait for the deadline.
type fakeDiskUsage struct {
	block     map[types.DiskUsageObject]bool
	fail      map[types.DiskUsageObject]error
	calls     []types.DiskUsageObject
	deadlines map[types.DiskUsageObject]time.Duration
}

func (f *fakeDiskUsage) DiskUsage(ctx context.Context, options types.DiskUsageOptions) (types.DiskUsage, error) {
	if len(options.Types) != 1 {
		return types.DiskUsage{}, errors.New("expected exactly one part per call")
	}

	object := options.Types[0]
	f.calls = append(f.calls, object)

	if f.deadlines != nil {
		deadline, _ := ctx.Deadline()
		f.deadlines[object] = time.Until(deadline)
	}

	if f.block[object] {
		<-ctx.Done()

		return types.DiskUsage{}, ctx.Err()
	}

	if err := f.fail[object]; err != nil {
		return types.DiskUsage{}, err
	}

	switch object {
	case types.ImageObject:
		return types.DiskUsage{
			LayersSize: 500,
			Images:     []*image.Summary{{ID: "id", Size: 50, SharedSize: 10}},
		}, nil
	case types.ContainerObject:
		return types.DiskUsage{Containers: []*container.Summary{{
			ID: "web", SizeRw: 10, Labels: map[string]string{LabelComposeProject: "orchard"},
		}}}, nil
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
			name:         "volumes time out",
			api:          &fakeDiskUsage{block: map[types.DiskUsageObject]bool{types.VolumeObject: true}},
			wantMissing:  []string{StoragePartVolumes},
			wantEntries:  2,
			wantLayers:   true,
			wantCategory: StorageErrorTimeout,
		},
		{
			name:         "build cache times out",
			api:          &fakeDiskUsage{block: map[types.DiskUsageObject]bool{types.BuildCacheObject: true}},
			wantMissing:  []string{StoragePartBuildCache},
			wantEntries:  2,
			wantLayers:   true,
			wantCategory: StorageErrorTimeout,
		},
		{
			name:         "images time out",
			api:          &fakeDiskUsage{block: map[types.DiskUsageObject]bool{types.ImageObject: true}},
			wantMissing:  []string{StoragePartImages},
			wantEntries:  3,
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

			client := &Client{storageGuard: guard}

			got, err := client.collectStorageParts(t.Context(), tt.api, 20*time.Millisecond, nil)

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

			if slices.Equal(tt.wantMissing, []string{StoragePartVolumes}) {
				if got.Cleanup == nil || got.Cleanup.DanglingBytes != 40 || got.Cleanup.CacheBytes != 30 || len(got.Applications) != 1 || got.Applications[0].WritableBytes != 10 || got.Applications[0].VolumeBytes != 0 {
					t.Fatalf("volume failure affected independent estimates = %+v", got)
				}

				return
			}

			if len(tt.wantMissing) > 0 {
				if got.Cleanup != nil || len(got.Applications) > 0 {
					t.Fatalf("unsafe partial estimates = %+v", got)
				}

				return
			}

			if got.Cleanup == nil || got.Cleanup.DanglingBytes != 40 || len(got.Applications) != 1 {
				t.Fatalf("missing storage estimates = %+v", got)
			}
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

func TestStoragePartDeadlines(t *testing.T) {
	t.Parallel()

	api := &fakeDiskUsage{deadlines: make(map[types.DiskUsageObject]time.Duration)}
	guard := newRequestGuard(requestGuardConfig{MaxConcurrent: 1})

	client := &Client{storageGuard: guard}

	if _, err := client.collectStorageParts(t.Context(), api, volumeTimeout, nil); err != nil {
		t.Fatal(err)
	}

	for _, part := range storageParts {
		want := 50 * time.Second
		if part.object == types.VolumeObject {
			want = 4 * time.Minute
		}

		if got := api.deadlines[part.object]; got > want || got < want-time.Second {
			t.Errorf("%s budget = %v, want %v", part.name, got, want)
		}
	}
}

func TestStoragePublishesOnceBeforeVolumeWalk(t *testing.T) {
	t.Parallel()

	api := &fakeDiskUsage{}
	client := &Client{storageGuard: newRequestGuard(requestGuardConfig{})}
	client.SetCacheBudget(123)

	count := 0

	final, err := client.collectStorageParts(t.Context(), api, volumeTimeout, func(partial model.StorageUsage) {
		count++

		if !slices.Equal(api.calls, []types.DiskUsageObject{types.ImageObject, types.BuildCacheObject, types.ContainerObject}) {
			t.Errorf("calls before preview = %v", api.calls)
		}

		checkPendingVolumes(t, partial)
	})
	if err != nil || count != 1 || len(api.calls) != 4 || len(final.Entries) != 3 || final.Cleanup == nil || final.Cleanup.CacheBudgetBytes != 123 {
		t.Fatalf("final = %+v, err = %v, previews = %d, calls = %v", final, err, count, api.calls)
	}

	api.fail = map[types.DiskUsageObject]error{types.ContainerObject: context.DeadlineExceeded}

	if _, err := client.collectStorageParts(t.Context(), api, volumeTimeout, func(model.StorageUsage) { count++ }); err == nil || count != 1 {
		t.Fatal("failed container request must suppress early preview")
	}
}

func checkPendingVolumes(t *testing.T, partial model.StorageUsage) {
	t.Helper()

	if !slices.Equal(partial.Missing, []string{StoragePartVolumes}) || len(partial.Entries) != 2 ||
		len(partial.Applications) != 1 || partial.Applications[0].WritableBytes != 10 || partial.Applications[0].VolumeBytes != 0 ||
		partial.Cleanup == nil || partial.Cleanup.CacheBudgetBytes != 123 {
		t.Errorf("partial = %+v", partial)
	}
}

func TestStorageVolumeCooldown(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		api := &fakeDiskUsage{block: map[types.DiskUsageObject]bool{types.VolumeObject: true}}
		client := &Client{storageGuard: newRequestGuard(requestGuardConfig{MaxConcurrent: 1})}
		client.SetCacheBudget(123)

		previews := 0
		publish := func(model.StorageUsage) { previews++ }
		missing := []string{StoragePartVolumes}
		_, err := client.collectStorageParts(t.Context(), api, volumeTimeout, publish)
		checkStoragePartErrors(t, err, missing, StorageErrorTimeout)

		api.block = nil
		api.calls = nil

		time.Sleep(30*time.Minute - time.Second)

		skipped, err := client.collectStorageParts(t.Context(), api, volumeTimeout, publish)
		checkStoragePartErrors(t, err, missing, StorageErrorTimeout)
		checkPendingVolumes(t, skipped)

		if previews != 1 || !slices.Equal(api.calls, []types.DiskUsageObject{types.ImageObject, types.BuildCacheObject, types.ContainerObject}) {
			t.Fatalf("cooldown previews = %d, calls = %v", previews, api.calls)
		}

		time.Sleep(time.Second)

		final, err := client.collectStorageParts(t.Context(), api, volumeTimeout, publish)
		if err != nil || len(final.Missing) != 0 || len(final.Entries) != 3 || previews != 2 {
			t.Fatalf("retry = %+v, err = %v, previews = %d", final, err, previews)
		}
	})
}

func TestStorageParentDeadlineDoesNotDelayVolumeRetry(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		api := &fakeDiskUsage{block: map[types.DiskUsageObject]bool{types.VolumeObject: true}}
		client := &Client{storageGuard: newRequestGuard(requestGuardConfig{MaxConcurrent: 1})}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		_, err := client.collectStorageParts(ctx, api, volumeTimeout, nil)
		checkStoragePartErrors(t, err, []string{StoragePartVolumes}, StorageErrorTimeout)

		api.block = nil

		if _, err := client.collectStorageParts(t.Context(), api, volumeTimeout, nil); err != nil {
			t.Fatalf("parent deadline delayed next scan: %v", err)
		}
	})
}
