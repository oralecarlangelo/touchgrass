package docker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
)

type storageEngine interface {
	diskUsageAPI
	ContainerList(context.Context, container.ListOptions) ([]container.Summary, error)
}

// pacedStorage spreads the same all-state SizeRw queries used by Docker's
// container disk usage over the existing deadline. Other parts are unchanged.
type pacedStorage struct {
	storageEngine
}

func (p pacedStorage) DiskUsage(ctx context.Context, options types.DiskUsageOptions) (types.DiskUsage, error) {
	if len(options.Types) != 1 || options.Types[0] != types.ContainerObject {
		return p.storageEngine.DiskUsage(ctx, options)
	}

	inventory, err := p.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return types.DiskUsage{}, fmt.Errorf("listing storage inventory: %w", err)
	}

	const groupSize = 4
	// Bound total added delay to 15 seconds within the 50-second part budget.
	gaps := (len(inventory) - 1) / groupSize

	var pause time.Duration
	if gaps > 0 {
		pause = min(1500*time.Millisecond, 15*time.Second/time.Duration(gaps))
	}

	result := types.DiskUsage{Containers: make([]*container.Summary, 0, len(inventory))}
	for batch := range slices.Chunk(inventory, groupSize) {
		if len(result.Containers) > 0 {
			select {
			case <-ctx.Done():
				return types.DiskUsage{}, fmt.Errorf("waiting for storage batch: %w", ctx.Err())
			case <-time.After(pause):
			}
		}

		sized, err := p.sizeBatch(ctx, batch)
		if err != nil {
			return types.DiskUsage{}, err
		}

		result.Containers = append(result.Containers, sized...)
	}

	return result, nil
}

func (p pacedStorage) sizeBatch(ctx context.Context, batch []container.Summary) ([]*container.Summary, error) {
	ids := filters.NewArgs()

	for _, item := range batch {
		if item.ID == "" {
			return nil, errors.New("missing storage container id")
		}

		ids.Add("id", item.ID)
	}

	rows, err := p.ContainerList(ctx, container.ListOptions{All: true, Size: true, Filters: ids})
	if err != nil {
		return nil, fmt.Errorf("sizing storage batch: %w", err)
	}
	// A container may disappear mid-scan. Preserve the previous snapshot via
	// the normal partial-result path instead of publishing a lower total.
	sizes := make(map[string]*container.Summary, len(rows))
	for i := range rows {
		sizes[rows[i].ID] = &rows[i]
	}

	ordered := make([]*container.Summary, 0, len(batch))
	for _, item := range batch {
		row, ok := sizes[item.ID]
		if !ok {
			return nil, errors.New("storage inventory changed during sizing")
		}

		ordered = append(ordered, row)
	}

	return ordered, nil
}
