package docker

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

type sizeEngine struct {
	fakeDiskUsage
	rows    []container.Summary
	batches []int
	missing bool
	cancel  context.CancelFunc
}

func (s *sizeEngine) ContainerList(_ context.Context, opts container.ListOptions) ([]container.Summary, error) {
	if !opts.All {
		return nil, errors.New("stopped containers excluded")
	}

	if !opts.Size {
		return s.rows, nil
	}

	if s.cancel != nil {
		s.cancel()
	}

	ids := opts.Filters.Get("id")
	s.batches = append(s.batches, len(ids))

	rows := make([]container.Summary, 0, len(ids))
	for _, id := range ids {
		if s.missing {
			continue
		}

		rows = append(rows, container.Summary{ID: id, State: container.StateExited, SizeRw: 13})
	}

	return rows, nil
}

func TestStorageSchedule(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		engine := &sizeEngine{}
		for i := range 44 {
			engine.rows = append(engine.rows, container.Summary{ID: strconv.Itoa(i)})
		}

		reader := pacedStorage{storageEngine: engine}
		start := time.Now()

		usage, err := reader.DiskUsage(t.Context(), types.DiskUsageOptions{Types: []types.DiskUsageObject{types.ContainerObject}})
		if err != nil {
			t.Fatal(err)
		}

		if time.Since(start) != 15*time.Second || len(engine.batches) != 11 || len(usage.Containers) != 44 {
			t.Fatal("unexpected pacing or incomplete coverage", engine.batches)
		}

		for _, size := range engine.batches {
			if size != 4 {
				t.Fatal("unexpected batch size", size)
			}
		}

		for i, item := range usage.Containers {
			if item.ID != engine.rows[i].ID || item.SizeRw != 13 || item.State != container.StateExited {
				t.Fatal("incorrect storage entry", i)
			}
		}
	})
}

func TestStorageCancellationAndPartial(t *testing.T) {
	t.Parallel()

	engine := &sizeEngine{missing: true}
	for i := range 5 {
		engine.rows = append(engine.rows, container.Summary{ID: strconv.Itoa(i)})
	}

	reader := pacedStorage{storageEngine: engine}
	guard := newRequestGuard(requestGuardConfig{MaxConcurrent: 1})

	usage, err := (&Client{storageGuard: guard}).collectStorageParts(t.Context(), reader, StoragePartTimeout, nil)
	if err == nil || len(usage.Missing) != 1 || usage.Missing[0] != StoragePartContainers || len(engine.calls) != 3 {
		t.Fatal("missing container must only invalidate container storage")
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	engine.missing = false
	engine.cancel = cancel

	_, err = reader.DiskUsage(ctx, types.DiskUsageOptions{Types: []types.DiskUsageObject{types.ContainerObject}})
	if !errors.Is(err, context.Canceled) || len(engine.batches) != 2 {
		t.Fatal("continued collection after cancellation", err)
	}
}
