package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/distribution/reference"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// Image list paging bounds.
const (
	DefaultImagePerPage = 25
	MaxImagePerPage     = 100
	// maxNamedContainers caps how many container names a refusal lists.
	maxNamedContainers = 5
)

// User-facing image messages. The owner is not an engineer: keep them short.
const (
	msgImageNotFound     = "We couldn't find that image. It may already be gone."
	msgImageDependedOn   = "Docker won't remove this image because something still depends on it."
	msgTagEmpty          = "Enter a name like app:v2."
	msgTagInvalid        = "That name isn't valid. Use lowercase letters, numbers and dashes, like app:v2."
	msgTagDigest         = "A name can't include a digest. Use something like app:v2."
	msgTagAlreadyHere    = "This image already has that name."
	msgTagElsewhere      = "That name already belongs to another image. Remove it there first."
	msgTagNotOnImage     = "This image doesn't have that name."
	msgTagOnlyName       = "This is the image's only name. Delete the image instead."
	containerNamesJoiner = ", "
)

// imageEditor is the live daemon surface image changes need. The docker
// Client implements it; a querier without it cannot change images.
type imageEditor interface {
	InspectImage(ctx context.Context, ref string) (docker.ImageDetail, error)
	ListAll(ctx context.Context) ([]docker.Container, error)
	RemoveImage(ctx context.Context, detail docker.ImageDetail) (docker.ImageRemoveReport, error)
	TagImage(ctx context.Context, id, target string) error
	UntagImage(ctx context.Context, name string) (docker.ImageRemoveReport, error)
}

// ImagePage filters, sorts and pages the cached inventory.
func (s *System) ImagePage(query model.ImageQuery) model.ImagePage {
	s.storageMu.RLock()
	images := append([]model.ImageView{}, s.images...)
	s.storageMu.RUnlock()

	return pageImages(images, query)
}

// pageImages applies query to images. Page clamps into [1, last page].
func pageImages(images []model.ImageView, query model.ImageQuery) model.ImagePage {
	perPage := query.PerPage
	if perPage <= 0 {
		perPage = DefaultImagePerPage
	}

	perPage = min(perPage, MaxImagePerPage)

	matched := []model.ImageView{}

	for _, img := range images {
		if imageMatchesStatus(img, query.Status) && imageMatchesText(img, query.Q) {
			matched = append(matched, img)
		}
	}

	slices.SortStableFunc(matched, imageComparator(query.Sort, query.Order))

	lastPage := max(1, (len(matched)+perPage-1)/perPage)
	page := min(max(query.Page, 1), lastPage)
	start := min((page-1)*perPage, len(matched))
	end := min(start+perPage, len(matched))

	return model.ImagePage{
		Images:  append([]model.ImageView{}, matched[start:end]...),
		Total:   len(matched),
		Page:    page,
		PerPage: perPage,
		Summary: summarizeImageInventory(images),
	}
}

func imageMatchesStatus(img model.ImageView, status string) bool {
	switch status {
	case model.ImageStatusInUse:
		return img.Containers > 0
	case model.ImageStatusUnused:
		return img.Containers == 0
	case model.ImageStatusDangling:
		return img.Dangling
	default:
		return true
	}
}

// imageMatchesText is a case-insensitive substring match over tags,
// digests and id.
func imageMatchesText(img model.ImageView, q string) bool {
	needle := strings.ToLower(strings.TrimSpace(q))
	if needle == "" {
		return true
	}

	haystack := append(append([]string{img.ID}, img.RepoTags...), img.RepoDigests...)

	return slices.ContainsFunc(haystack, func(value string) bool {
		return strings.Contains(strings.ToLower(value), needle)
	})
}

// imageComparator orders by the sort key, then id for a stable page.
func imageComparator(sortKey, order string) func(a, b model.ImageView) int {
	return func(a, b model.ImageView) int {
		var result int

		switch sortKey {
		case model.ImageSortSize:
			result = cmp.Compare(a.SizeBytes, b.SizeBytes)
		case model.ImageSortName:
			result = cmp.Compare(imageSortName(a), imageSortName(b))
		case model.ImageSortContainers:
			result = cmp.Compare(a.Containers, b.Containers)
		default:
			result = a.CreatedAt.Compare(b.CreatedAt)
		}

		if order != model.ImageOrderAsc {
			result = -result
		}

		if result != 0 {
			return result
		}

		return cmp.Compare(a.ID, b.ID)
	}
}

// imageSortName is the first tag, else first digest, else id; unnamed
// images sort after named ones in ascending order.
func imageSortName(img model.ImageView) string {
	switch {
	case len(img.RepoTags) > 0:
		return strings.ToLower(img.RepoTags[0])
	case len(img.RepoDigests) > 0:
		return "~" + strings.ToLower(img.RepoDigests[0])
	default:
		return "~~" + img.ID
	}
}

// summarizeImageInventory totals every image. Dangling counts only
// dangling images no container uses, matching what prune can remove.
func summarizeImageInventory(images []model.ImageView) model.ImageSummary {
	summary := model.ImageSummary{Count: len(images)}

	for _, img := range images {
		summary.SizeBytes += img.SizeBytes

		if img.Containers > 0 {
			summary.InUseCount++
		} else {
			summary.UnusedCount++
		}

		if img.Dangling && img.Containers == 0 {
			summary.DanglingCount++
			summary.DanglingBytes += img.SizeBytes
		}
	}

	return summary
}

// DeleteImage removes an image no container uses, never forcing. The
// container check asks the daemon live, not the cache.
func (s *System) DeleteImage(ctx context.Context, id string) (model.ImageChangeView, error) {
	if s.disableDockerPolling {
		return model.ImageChangeView{}, fmt.Errorf("%w: Docker image management is disabled", ErrInvalidInput)
	}

	editor, err := s.imageEditor()
	if err != nil {
		return model.ImageChangeView{}, err
	}

	detail, err := inspectImage(ctx, editor, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			s.forgetImage(id)
		}
		return model.ImageChangeView{}, err
	}

	containers, err := editor.ListAll(ctx)
	if err != nil {
		return model.ImageChangeView{}, fmt.Errorf("listing containers: %w", err)
	}

	if users := imageUsers(containers, detail.ID); len(users) > 0 {
		return model.ImageChangeView{}, fmt.Errorf("%w: %s", ErrConflict, inUseMessage(users))
	}

	report, err := editor.RemoveImage(ctx, detail)
	if err != nil {
		if errors.Is(err, docker.ErrImageNotFound) {
			s.forgetImage(detail.ID)
		}
		return model.ImageChangeView{}, imageChangeError(err)
	}

	s.forgetImage(detail.ID)

	return model.ImageChangeView{Deleted: report.Deleted, Untagged: report.Untagged}, nil
}

// TagImage adds a name to an image. It never moves a name that already
// points at another image.
func (s *System) TagImage(ctx context.Context, id, rawTag string) (model.ImageView, error) {
	if s.disableDockerPolling {
		return model.ImageView{}, fmt.Errorf("%w: Docker image management is disabled", ErrInvalidInput)
	}

	editor, err := s.imageEditor()
	if err != nil {
		return model.ImageView{}, err
	}

	name, err := ParseImageTag(rawTag)
	if err != nil {
		return model.ImageView{}, err
	}

	detail, err := inspectImage(ctx, editor, id)
	if err != nil {
		return model.ImageView{}, err
	}

	existing, err := editor.InspectImage(ctx, name)

	switch {
	case err == nil && existing.ID == detail.ID:
		return model.ImageView{}, fmt.Errorf("%w: %s", ErrConflict, msgTagAlreadyHere)
	case err == nil:
		return model.ImageView{}, fmt.Errorf("%w: %s", ErrConflict, msgTagElsewhere)
	case !errors.Is(err, docker.ErrImageNotFound):
		return model.ImageView{}, fmt.Errorf("checking image name: %w", err)
	}

	if err := editor.TagImage(ctx, detail.ID, name); err != nil {
		return model.ImageView{}, imageChangeError(err)
	}

	s.afterImageChange(ctx)

	return s.cachedImage(detail.ID), nil
}

// UntagImage removes one of an image's names, refusing its last one.
func (s *System) UntagImage(ctx context.Context, id, rawTag string) (model.ImageChangeView, error) {
	if s.disableDockerPolling {
		return model.ImageChangeView{}, fmt.Errorf("%w: Docker image management is disabled", ErrInvalidInput)
	}

	editor, err := s.imageEditor()
	if err != nil {
		return model.ImageChangeView{}, err
	}

	name, err := ParseImageTag(rawTag)
	if err != nil {
		return model.ImageChangeView{}, err
	}

	detail, err := inspectImage(ctx, editor, id)
	if err != nil {
		return model.ImageChangeView{}, err
	}

	if !slices.ContainsFunc(detail.RepoTags, func(tag string) bool { return sameImageName(tag, name) }) {
		return model.ImageChangeView{}, fmt.Errorf("%w: %s", ErrNotFound, msgTagNotOnImage)
	}

	if len(detail.RepoTags) == 1 {
		return model.ImageChangeView{}, fmt.Errorf("%w: %s", ErrConflict, msgTagOnlyName)
	}

	report, err := editor.UntagImage(ctx, name)
	if err != nil {
		return model.ImageChangeView{}, imageChangeError(err)
	}

	s.afterImageChange(ctx)

	return model.ImageChangeView{Deleted: report.Deleted, Untagged: report.Untagged}, nil
}

// ParseImageTag validates a repo:tag name and returns its familiar form.
// A name without a tag gets ":latest", as the docker CLI does.
func ParseImageTag(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: %s", ErrInvalidInput, msgTagEmpty)
	}

	named, err := reference.ParseNormalizedNamed(trimmed)
	if err != nil {
		if strings.Contains(trimmed, "@") {
			return "", fmt.Errorf("%w: %s", ErrInvalidInput, msgTagDigest)
		}

		return "", fmt.Errorf("%w: %s", ErrInvalidInput, msgTagInvalid)
	}

	if _, isDigested := named.(reference.Digested); isDigested {
		return "", fmt.Errorf("%w: %s", ErrInvalidInput, msgTagDigest)
	}

	return reference.FamiliarString(reference.TagNameOnly(named)), nil
}

// sameImageName compares two names after normalization, so
// "docker.io/library/nginx:latest" matches "nginx".
func sameImageName(a, b string) bool {
	left, leftErr := ParseImageTag(a)
	right, rightErr := ParseImageTag(b)

	return leftErr == nil && rightErr == nil && left == right
}

func (s *System) imageEditor() (imageEditor, error) {
	editor, ok := s.docker.(imageEditor)
	if !ok {
		return nil, errors.New("docker image changes unavailable")
	}

	return editor, nil
}

func inspectImage(ctx context.Context, editor imageEditor, id string) (docker.ImageDetail, error) {
	if strings.TrimSpace(id) == "" {
		return docker.ImageDetail{}, fmt.Errorf("%w: %s", ErrNotFound, msgImageNotFound)
	}

	detail, err := editor.InspectImage(ctx, id)
	if err != nil {
		return docker.ImageDetail{}, imageChangeError(err)
	}

	return detail, nil
}

// imageChangeError maps daemon outcomes to the service error kinds.
func imageChangeError(err error) error {
	switch {
	case errors.Is(err, docker.ErrImageNotFound):
		return fmt.Errorf("%w: %s", ErrNotFound, msgImageNotFound)
	case errors.Is(err, docker.ErrImageConflict):
		return fmt.Errorf("%w: %s", ErrConflict, msgImageDependedOn)
	default:
		return err
	}
}

// imageUsers names every container, running or stopped, built from id.
func imageUsers(containers []docker.Container, id string) []string {
	names := []string{}

	for _, ctr := range containers {
		if ctr.ImageID != id {
			continue
		}

		name := ctr.Name
		if name == "" {
			name = shortID(strings.TrimPrefix(ctr.ID, "sha256:"))
		}

		names = append(names, name)
	}

	slices.Sort(names)

	return names
}

// inUseMessage is the plain refusal naming the containers.
func inUseMessage(names []string) string {
	shown := names[:min(len(names), maxNamedContainers)]
	list := strings.Join(shown, containerNamesJoiner)

	if extra := len(names) - len(shown); extra > 0 {
		list += fmt.Sprintf(" and %d more", extra)
	}

	noun := "containers"
	if len(names) == 1 {
		noun = "container"
	}

	return fmt.Sprintf("This image is used by %d %s (%s). Stop and remove them first.", len(names), noun, list)
}

// forgetImage applies confirmed removals immediately, even when Docker is
// slow to list images. The storage worker reconciles shared layers and tags.
func (s *System) forgetImage(id string) {
	s.storageMu.Lock()
	s.images = slices.DeleteFunc(s.images, func(img model.ImageView) bool { return img.ID == id })
	s.invalidateImagesLocked(true)
	s.storageMu.Unlock()
}

// Invalidate the in-flight read before queuing reconciliation. The previous
// caller still closes its completion channel, but can no longer publish.
func (s *System) invalidateImagesLocked(queue bool) {
	s.imageGeneration++
	s.storage.Cleanup = nil
	s.imageRead = nil
	s.imagesFreshness.Stale = true
	s.imagesFreshness.LastErrorCategory = "refresh_pending"

	if queue {
		select {
		case s.imageRefresh <- struct{}{}:
		default:
		}
	}
}

// afterImageChange refreshes the cache now so the next list is correct;
// a failed refresh leaves it marked stale.
func (s *System) afterImageChange(ctx context.Context) {
	s.invalidateImages()
	s.refreshImages(context.WithoutCancel(ctx))
}

// Invalidate both image views before refreshing the fast inventory. A slow
// storage scan that already sampled the old images must not reinstate its preview.
func (s *System) invalidateImages() {
	s.storageMu.Lock()
	s.invalidateImagesLocked(false)
	s.storageMu.Unlock()
}

// cachedImage returns the cached view of id, or a bare one if the
// refresh has not caught it.
func (s *System) cachedImage(id string) model.ImageView {
	s.storageMu.RLock()
	defer s.storageMu.RUnlock()

	for _, img := range s.images {
		if img.ID == id {
			return img
		}
	}

	return model.ImageView{ID: id, RepoTags: []string{}, RepoDigests: []string{}}
}

// nonNil keeps JSON lists as [] rather than null.
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}

	return values
}
