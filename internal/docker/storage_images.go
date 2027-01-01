package docker

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/system"
	"github.com/docker/docker/client"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// Only use a verified daemon/API combination. With the containerd snapshotter
// Docker 29.4.0 hides only dangling intermediate images from system/df.
// The classic image store's dangling filter does not include those parents.
func canShareImages(info system.Info, version string) bool {
	return info.ServerVersion == "29.4.0" && version == "1.51" &&
		slices.Contains(info.DriverStatus, [2]string{"driver-type", "io.containerd.snapshotter.v1"})
}

// CanShareImages requires a recent successful local daemon heartbeat.
func (c *Client) CanShareImages() bool {
	return os.Getenv("TOUCHGRASS_DOCKER_DF_INVENTORY") == "1" &&
		c.cli.DaemonHost() == client.DefaultDockerHost && c.shareImagesUntil.Load() > time.Now().Unix()
}

type inventoryStorage struct {
	pacedStorage
	observe func(types.DiskUsage, error)
}

// StorageWithImages publishes a validated current inventory during the layer
// scan. An unavailable or ambiguous result requests a normal list via nil.
func (c *Client) StorageWithImages(
	ctx context.Context,
	publish func([]Image),
	progress func(model.StorageUsage),
) (model.StorageUsage, error) {
	parts := &inventoryStorage{
		pacedStorage: pacedStorage{storageEngine: c.cli},
		observe: func(usage types.DiskUsage, err error) {
			if err != nil || !c.CanShareImages() {
				publish(nil)

				return
			}

			publish(c.inventoryFromLayers(ctx, usage.Images))
		},
	}

	return c.collectStorageParts(ctx, parts, volumeTimeout, progress)
}

func (c *Client) inventoryFromLayers(ctx context.Context, rows []*image.Summary) []Image {
	if len(rows) == 0 {
		return nil
	}

	summaries := make([]image.Summary, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.ID == "" || row.Size < 0 || row.Containers < 0 || len(row.RepoTags) == 0 {
			return nil
		}

		summaries = append(summaries, *row)
	}

	// Prove no hidden intermediate image exists. Any dangling result,
	// transport failure or incomplete response requires the full inventory.
	dangling, err := guardedCall(ctx, c.guard, 500*time.Millisecond, func(listCtx context.Context) ([]image.Summary, error) {
		return c.cli.ImageList(listCtx, image.ListOptions{
			All: true, Filters: filters.NewArgs(filters.Arg("dangling", "true")),
		})
	})
	if err != nil || dangling == nil || len(dangling) > 0 {
		return nil
	}

	return summarizeImages(summaries)
}
