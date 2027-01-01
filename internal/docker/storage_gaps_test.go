package docker

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/docker/docker/api/types"
)

type timedStorage struct {
	fakeDiskUsage
	starts []time.Time
}

func (s *timedStorage) DiskUsage(ctx context.Context, opts types.DiskUsageOptions) (types.DiskUsage, error) {
	s.starts = append(s.starts, time.Now())

	return s.fakeDiskUsage.DiskUsage(ctx, opts)
}

func TestStoragePartGaps(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		budget      time.Duration
		block       bool
		first, step time.Duration
	}{
		{"normal", 210 * time.Second, false, 2 * time.Second, 2 * time.Second},
		{"slow", 210 * time.Second, true, 2 * time.Second, 52 * time.Second},
		{"tight", 200 * time.Second, true, 0, 50 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), tt.budget)
				defer cancel()

				start := time.Now()
				engine := &timedStorage{}
				want := make([]time.Time, 0, len(storageParts))

				engine.block = make(map[types.DiskUsageObject]bool)
				for i, part := range storageParts {
					engine.block[part.object] = tt.block
					want = append(want, start.Add(tt.first+time.Duration(i)*tt.step))
				}

				guard := newRequestGuard(requestGuardConfig{MaxConcurrent: 1, FailureLimit: 10})

				usage, err := (&Client{storageGuard: guard}).collectStorageParts(ctx, engine, StoragePartTimeout, nil)
				if !slices.EqualFunc(engine.starts, want, time.Time.Equal) {
					t.Fatalf("starts = %v, want %v", engine.starts, want)
				}

				if tt.block {
					assertPartTimeouts(t, err)

					return
				}

				if err != nil || len(usage.Missing) != 0 || len(usage.Entries) != 3 {
					t.Fatal("lost storage data", err)
				}
			})
		})
	}
}

func assertPartTimeouts(t *testing.T, err error) {
	t.Helper()

	var failed *StorageCollectionError
	if !errors.As(err, &failed) || len(failed.Parts) != len(storageParts) {
		t.Fatalf("expected one timeout per part, got %v", err)
	}

	for _, part := range failed.Parts {
		if !errors.Is(part.Err, context.DeadlineExceeded) || part.Duration != StoragePartTimeout {
			t.Fatalf("changed timeout for %s: %v", part.Part, part.Duration)
		}
	}
}

func TestStoragePartGapCancellation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 210*time.Second)
		defer cancel()

		guard := newRequestGuard(requestGuardConfig{MaxConcurrent: 1})
		engine := &timedStorage{}
		done := make(chan error, 1)

		go func() {
			_, err := (&Client{storageGuard: guard}).collectStorageParts(ctx, engine, StoragePartTimeout, nil)
			done <- err
		}()

		time.Sleep(3 * time.Second)
		synctest.Wait()

		if len(guard.permits) != 0 || len(engine.starts) != 1 {
			t.Fatal("pacing must release the storage permit between calls")
		}

		cancel()

		var failed *StorageCollectionError
		if err := <-done; !errors.As(err, &failed) || len(failed.Parts) != 3 || len(engine.starts) != 1 {
			t.Fatal("continued collection after cancellation", err)
		}

		for _, part := range failed.Parts {
			if !errors.Is(part.Err, context.Canceled) {
				t.Fatal("expected cancellation", part.Err)
			}
		}
	})
}
