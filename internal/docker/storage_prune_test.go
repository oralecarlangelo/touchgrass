package docker

import (
	"context"
	"errors"
	"testing"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
)

type pruneStub struct {
	inventory []image.Summary
	failure   error
	all       bool
	filters   filters.Args
}

func (p *pruneStub) ImageList(_ context.Context, options image.ListOptions) ([]image.Summary, error) {
	p.all = options.All

	return p.inventory, p.failure
}

func (p *pruneStub) ImagesPrune(_ context.Context, args filters.Args) (image.PruneReport, error) {
	p.filters = args

	return image.PruneReport{SpaceReclaimed: 25}, nil
}

func TestPruneChecksLiveInventoryBeforeDeletion(t *testing.T) {
	t.Parallel()

	unavailable := errors.New("unavailable")
	keep := map[string]string{"touchgrass.keep": "true"}

	tests := []struct {
		name      string
		extra     image.Summary
		failure   error
		wantError error
	}{
		{name: "digest only", extra: image.Summary{RepoDigests: []string{digestRef}}, wantError: ErrPruneProtected},
		{name: "digest in repo tags", extra: image.Summary{RepoTags: []string{digestRef}}, wantError: ErrPruneProtected},
		{name: "keep untagged", extra: image.Summary{Labels: keep}, wantError: ErrPruneProtected},
		{name: "inventory unavailable", failure: unavailable, wantError: unavailable},
		{name: "tagged rollback", extra: image.Summary{RepoTags: []string{"garden:rollback"}, Labels: keep}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			api := &pruneStub{inventory: []image.Summary{{ID: "old"}, tt.extra}, failure: tt.failure}
			guard := newRequestGuard(requestGuardConfig{FailureLimit: 1})

			report, err := pruneDangling(t.Context(), guard, api)
			if !errors.Is(err, tt.wantError) || !api.all {
				t.Fatalf("all=%v error=%v, want %v", api.all, err, tt.wantError)
			}

			if tt.wantError != nil {
				if api.filters.Len() != 0 || report.ReclaimedBytes != 0 {
					t.Fatal("unsafe inventory reached Docker prune")
				}

				if errors.Is(err, ErrPruneProtected) && guard.isOpen() {
					t.Fatal("a policy denial tripped the daemon guard")
				}

				return
			}

			if !api.filters.ExactMatch("dangling", "true") ||
				!api.filters.ExactMatch("label!", "touchgrass.keep=true") || report.ReclaimedBytes != 25 {
				t.Fatalf("filters=%v report=%+v", api.filters, report)
			}
		})
	}
}
