package docker

import (
	"slices"
	"testing"

	"github.com/docker/docker/api/types/image"
)

// digestRef is a repo digest that must never be shown as a tag.
const digestRef = "app@sha256:aa"

func TestSummarizeImages(t *testing.T) {
	t.Parallel()

	summaries := []image.Summary{
		{ID: "sha256:old", RepoTags: []string{"app:v1"}, Size: 100, Created: 100, Containers: 1},
		{ID: "sha256:dangling", Size: 50, Created: 300},
		{ID: "sha256:none", RepoTags: []string{"<none>:<none>"}, Size: 60, Created: 200},
		{ID: "sha256:new", RepoTags: []string{"app:v2", "app:latest"}, Size: 120, Created: 400},
	}

	got := summarizeImages(summaries)

	if len(got) != 4 {
		t.Fatalf("summarizeImages() = %d images, want 4", len(got))
	}

	// Newest first.
	if got[0].ID != "sha256:new" || got[3].ID != "sha256:old" {
		t.Errorf("order = %s..%s, want new..old", got[0].ID, got[3].ID)
	}

	byID := map[string]Image{}
	for _, img := range got {
		byID[img.ID] = img
	}

	if byID["sha256:dangling"].Dangling != true {
		t.Error("untagged image Dangling = false, want true")
	}

	if byID["sha256:none"].Dangling != true {
		t.Error("<none> image Dangling = false, want true")
	}

	if byID["sha256:new"].Dangling != false {
		t.Error("tagged image Dangling = true, want false")
	}

	if len(byID["sha256:new"].RepoTags) != 2 {
		t.Errorf("RepoTags = %v, want both tags", byID["sha256:new"].RepoTags)
	}

	if byID["sha256:old"].Containers != 1 || byID["sha256:old"].Size != 100 {
		t.Errorf("old = %+v, want containers/size carried", byID["sha256:old"])
	}
}

func TestSplitImageNames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		repoTags    []string
		repoDigests []string
		wantTags    []string
		wantDigests []string
	}{
		{
			name:        "digest names mixed into tags",
			repoTags:    []string{"app:v1", digestRef, "<none>:<none>"},
			repoDigests: []string{digestRef, "<none>@<none>"},
			wantTags:    []string{"app:v1"},
			wantDigests: []string{digestRef},
		},
		{
			name:        "no names",
			wantTags:    []string{},
			wantDigests: []string{},
		},
		{
			name:        "duplicates sorted",
			repoTags:    []string{"b:1", "a:1", "b:1"},
			repoDigests: []string{"b@sha256:bb", "a@sha256:aa"},
			wantTags:    []string{"a:1", "b:1"},
			wantDigests: []string{"a@sha256:aa", "b@sha256:bb"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tags, digests := splitImageNames(tt.repoTags, tt.repoDigests)
			if !slices.Equal(tags, tt.wantTags) || !slices.Equal(digests, tt.wantDigests) {
				t.Errorf("splitImageNames() = %v, %v, want %v, %v", tags, digests, tt.wantTags, tt.wantDigests)
			}
		})
	}
}

func TestSummarizeImagesDigestOnlyIsDangling(t *testing.T) {
	t.Parallel()

	got := summarizeImages([]image.Summary{{ID: "sha256:d", RepoTags: []string{digestRef}}})
	if !got[0].Dangling || len(got[0].RepoTags) != 0 || len(got[0].RepoDigests) != 1 {
		t.Errorf("digest-only image = %+v, want dangling with one digest", got[0])
	}
}

func TestCountRemoval(t *testing.T) {
	t.Parallel()

	got := countRemoval([]image.DeleteResponse{{Untagged: "app:v1"}, {Deleted: "sha256:a"}, {Deleted: "sha256:b"}})
	if got.Deleted != 2 || got.Untagged != 1 {
		t.Errorf("countRemoval() = %+v, want 2 deleted 1 untagged", got)
	}
}
