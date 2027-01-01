package docker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/system"
)

// Image is one local daemon image.
type Image struct {
	ID          string
	RepoTags    []string
	RepoDigests []string
	Size        int64
	Created     int64
	Containers  int64
	Dangling    bool
}

// DaemonInfo is the subset of docker info the System screen needs.
type DaemonInfo struct {
	ServerVersion   string
	Architecture    string
	OperatingSystem string
	KernelVersion   string
	NCPU            int
	MemTotal        int64
	ContainersRun   int
	ContainersStop  int
	ImageCount      int
}

// PruneReport counts one dangling-prune run.
type PruneReport struct {
	Deleted        int
	ReclaimedBytes int64
}

// Images lists local daemon images, newest first.
func (c *Client) Images(ctx context.Context) ([]Image, error) {
	summaries, err := guardedCall(ctx, c.guard, defaultDockerCallTimeout,
		func(callCtx context.Context) ([]image.Summary, error) {
			return c.cli.ImageList(callCtx, image.ListOptions{All: true})
		})
	if err != nil {
		return nil, fmt.Errorf("listing images: %w", err)
	}

	return summarizeImages(summaries), nil
}

// summarizeImages maps daemon summaries, flagging untagged images as
// dangling and sorting newest first.
func summarizeImages(summaries []image.Summary) []Image {
	images := make([]Image, 0, len(summaries))

	for _, summary := range summaries {
		tags, digests := splitImageNames(summary.RepoTags, summary.RepoDigests)
		images = append(images, Image{
			ID:          summary.ID,
			RepoTags:    tags,
			RepoDigests: digests,
			Size:        summary.Size,
			Created:     summary.Created,
			Containers:  summary.Containers,
			Dangling:    len(tags) == 0,
		})
	}

	slices.SortStableFunc(images, func(a, b Image) int {
		switch {
		case a.Created > b.Created:
			return -1
		case a.Created < b.Created:
			return 1
		default:
			return strings.Compare(a.ID, b.ID)
		}
	})

	return images
}

// splitImageNames separates real repo:tag names from repo@digest names.
// Some daemons report digest names inside RepoTags; both lists drop
// <none> placeholders, are de-duplicated and sorted.
func splitImageNames(repoTags, repoDigests []string) ([]string, []string) {
	tags := []string{}
	digests := []string{}

	for _, name := range append(append([]string{}, repoTags...), repoDigests...) {
		switch {
		case name == "" || strings.HasPrefix(name, "<none>"):
			continue
		case strings.Contains(name, "@"):
			digests = append(digests, name)
		default:
			tags = append(tags, name)
		}
	}

	slices.Sort(tags)
	slices.Sort(digests)

	return slices.Compact(tags), slices.Compact(digests)
}

const keepImageLabel = "touchgrass.keep"

// ErrPruneProtected means the daemon's dangling prune may include an
// untagged image that must be retained.
var ErrPruneProtected = errors.New("untagged image has a protected reference")

type pruneAPI interface {
	ImageList(context.Context, image.ListOptions) ([]image.Summary, error)
	ImagesPrune(context.Context, filters.Args) (image.PruneReport, error)
}

// PruneImages removes dangling images only, never tagged ones.
func (c *Client) PruneImages(ctx context.Context) (PruneReport, error) {
	return pruneDangling(ctx, c.guard, c.cli)
}

func pruneDangling(ctx context.Context, guard *requestGuard, api pruneAPI) (PruneReport, error) {
	blocked := false

	report, err := guardedCall(ctx, guard, defaultDockerPruneTimeout,
		func(callCtx context.Context) (image.PruneReport, error) {
			// Classic Docker may prune digest-only references and ancestor
			// images. Recheck all references here rather than relying on the
			// sampled inventory. Policy denials must not trip daemon backoff.
			images, err := api.ImageList(callCtx, image.ListOptions{All: true})
			if err != nil {
				return image.PruneReport{}, fmt.Errorf("checking image references: %w", err)
			}

			for _, img := range images {
				tags, digests := splitImageNames(img.RepoTags, img.RepoDigests)
				if len(tags) == 0 && (len(digests) > 0 || img.Labels[keepImageLabel] == "true") {
					blocked = true

					return image.PruneReport{}, nil
				}
			}

			return api.ImagesPrune(callCtx, filters.NewArgs(
				filters.Arg("dangling", "true"),
				filters.Arg("label!", keepImageLabel+"=true"),
			))
		})
	if err != nil {
		return PruneReport{}, fmt.Errorf("pruning dangling images: %w", err)
	}

	if blocked {
		return PruneReport{}, ErrPruneProtected
	}

	reclaimed := min(report.SpaceReclaimed, math.MaxInt64)

	return PruneReport{
		Deleted:        len(report.ImagesDeleted),
		ReclaimedBytes: int64(reclaimed),
	}, nil
}

// DaemonInfo queries docker info for the System screen.
func (c *Client) DaemonInfo(ctx context.Context) (DaemonInfo, error) {
	info, err := guardedCall(ctx, c.guard, defaultDockerCallTimeout,
		func(callCtx context.Context) (system.Info, error) {
			return c.cli.Info(callCtx)
		})
	if err != nil {
		c.shareImagesUntil.Store(0)

		return DaemonInfo{}, fmt.Errorf("querying daemon info: %w", err)
	}

	var until int64
	if canShareImages(info, c.cli.ClientVersion()) {
		until = time.Now().Add(2 * time.Minute).Unix()
	}

	c.shareImagesUntil.Store(until)

	return DaemonInfo{
		ServerVersion:   info.ServerVersion,
		Architecture:    info.Architecture,
		OperatingSystem: info.OperatingSystem,
		KernelVersion:   info.KernelVersion,
		NCPU:            info.NCPU,
		MemTotal:        info.MemTotal,
		ContainersRun:   info.ContainersRunning,
		ContainersStop:  info.ContainersStopped,
		ImageCount:      info.Images,
	}, nil
}
