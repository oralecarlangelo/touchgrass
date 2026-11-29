package docker

import (
	"context"
	"errors"
	"fmt"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/image"
)

var (
	// ErrImageNotFound reports an image reference the daemon does not know.
	ErrImageNotFound = errors.New("image not found")
	// ErrImageConflict reports a daemon refusal because something still
	// depends on the image (a container or a child image).
	ErrImageConflict = errors.New("image in use")
)

// ImageDetail is the live identity of one image: its id and every name.
type ImageDetail struct {
	ID          string
	RepoTags    []string
	RepoDigests []string
}

// ImageRemoveReport counts what one removal did on the daemon.
type ImageRemoveReport struct {
	Deleted  int
	Untagged int
}

// imageLookup carries a not-found outcome through guardedCall without
// counting it as a daemon failure.
type imageLookup struct {
	response image.InspectResponse
	found    bool
}

// InspectImage resolves an id or name to the image's live identity.
func (c *Client) InspectImage(ctx context.Context, ref string) (ImageDetail, error) {
	lookup, err := guardedCall(ctx, c.guard, defaultDockerCallTimeout,
		func(callCtx context.Context) (imageLookup, error) {
			response, inspectErr := c.cli.ImageInspect(callCtx, ref)
			if cerrdefs.IsNotFound(inspectErr) {
				return imageLookup{}, nil
			}

			return imageLookup{response: response, found: inspectErr == nil}, inspectErr
		})
	if err != nil {
		return ImageDetail{}, fmt.Errorf("inspecting image: %w", err)
	}

	if !lookup.found {
		return ImageDetail{}, ErrImageNotFound
	}

	tags, digests := splitImageNames(lookup.response.RepoTags, lookup.response.RepoDigests)

	return ImageDetail{ID: lookup.response.ID, RepoTags: tags, RepoDigests: digests}, nil
}

// TagImage adds target as a name of the image id.
func (c *Client) TagImage(ctx context.Context, id, target string) error {
	found, err := guardedCall(ctx, c.guard, defaultDockerCallTimeout,
		func(callCtx context.Context) (bool, error) {
			tagErr := c.cli.ImageTag(callCtx, id, target)
			if cerrdefs.IsNotFound(tagErr) {
				return false, nil
			}

			return tagErr == nil, tagErr
		})
	if err != nil {
		return fmt.Errorf("tagging image: %w", err)
	}

	if !found {
		return ErrImageNotFound
	}

	return nil
}

// UntagImage removes one name. The daemon deletes the image only when
// the name was its last reference; it never forces.
func (c *Client) UntagImage(ctx context.Context, name string) (ImageRemoveReport, error) {
	report, found, err := c.removeRef(ctx, name)
	if err != nil {
		return ImageRemoveReport{}, err
	}

	if !found {
		return ImageRemoveReport{}, ErrImageNotFound
	}

	return report, nil
}

// RemoveImage deletes an image without force: it drops each name, then
// the id itself if the image survived its names.
func (c *Client) RemoveImage(ctx context.Context, detail ImageDetail) (ImageRemoveReport, error) {
	total := ImageRemoveReport{}

	refs := append(append([]string{}, detail.RepoTags...), detail.RepoDigests...)
	refs = append(refs, detail.ID)

	removedAny := false

	for _, ref := range refs {
		report, found, err := c.removeRef(ctx, ref)
		if err != nil {
			return total, err
		}

		removedAny = removedAny || found
		total.Deleted += report.Deleted
		total.Untagged += report.Untagged
	}

	if !removedAny {
		return total, ErrImageNotFound
	}

	return total, nil
}

// removeRef removes one reference, reporting found=false when the
// daemon no longer knows it.
func (c *Client) removeRef(ctx context.Context, ref string) (ImageRemoveReport, bool, error) {
	type removal struct {
		responses []image.DeleteResponse
		found     bool
		conflict  bool
	}

	result, err := guardedCall(ctx, c.guard, defaultDockerPruneTimeout,
		func(callCtx context.Context) (removal, error) {
			responses, removeErr := c.cli.ImageRemove(callCtx, ref, image.RemoveOptions{PruneChildren: true})

			switch {
			case cerrdefs.IsNotFound(removeErr):
				return removal{}, nil
			case cerrdefs.IsConflict(removeErr):
				// A refusal is an answer, not a daemon failure.
				return removal{conflict: true}, nil
			}

			return removal{responses: responses, found: removeErr == nil}, removeErr
		})
	if err != nil {
		return ImageRemoveReport{}, false, fmt.Errorf("removing image: %w", err)
	}

	if result.conflict {
		return ImageRemoveReport{}, false, ErrImageConflict
	}

	return countRemoval(result.responses), result.found, nil
}

// countRemoval tallies deleted layers and untagged names.
func countRemoval(responses []image.DeleteResponse) ImageRemoveReport {
	report := ImageRemoveReport{}

	for _, response := range responses {
		if response.Deleted != "" {
			report.Deleted++
		}

		if response.Untagged != "" {
			report.Untagged++
		}
	}

	return report
}
