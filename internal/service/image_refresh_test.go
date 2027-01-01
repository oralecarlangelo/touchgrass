package service

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

type delayedImageList struct {
	stubDaemonQuerier
	calls atomic.Int32
}

func (d *delayedImageList) Images(ctx context.Context) ([]docker.Image, error) {
	if d.calls.Add(1) == 1 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}

		return []docker.Image{{ID: imgA}}, nil
	}

	return []docker.Image{{ID: imgB}}, nil
}

func TestImageRefreshCoalescesOnlyConcurrentLists(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		daemon := &delayedImageList{}
		system := testSystem(t, daemon)

		go system.refreshImages(t.Context())

		synctest.Wait()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		system.refreshImages(ctx)

		for range 3 {
			go system.refreshImages(t.Context())
		}

		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()

		if calls := daemon.calls.Load(); calls != 1 {
			t.Fatalf("got %d concurrent daemon listings, want 1", calls)
		}

		system.refreshImages(t.Context())

		if daemon.calls.Load() != 2 || system.ImagePage(model.ImageQuery{}).Images[0].ID != imgB {
			t.Fatal("a later refresh must collect new data")
		}
	})
}

func TestImageRefreshRejectsPreEditResult(t *testing.T) {
	t.Parallel()

	const (
		pruned  = "pruned images"
		renamed = "renamed image"
		removed = "confirmed removal"
	)

	for _, action := range []string{pruned, renamed, removed} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				daemon := &delayedImageList{}
				system := testSystem(t, daemon)

				go system.refreshImages(t.Context())

				synctest.Wait()

				switch action {
				case pruned:
					if _, err := system.PruneImages(t.Context()); err != nil {
						t.Fatal(err)
					}
				case removed:
					system.forgetImage(imgA)
				case renamed:
					system.afterImageChange(t.Context())
				}

				if action != renamed {
					// A scheduled list wins the select before the urgent signal.
					system.refreshImages(t.Context())
				}

				time.Sleep(time.Second)
				synctest.Wait()

				page := system.ImagePage(model.ImageQuery{})
				if daemon.calls.Load() != 2 || page.Total != 1 || page.Images[0].ID != imgB || system.ImagesFreshness().Stale {
					t.Fatal("old snapshot won or mutation joined a pre-edit list")
				}

				if len(system.imageRefresh) != 0 {
					t.Fatal("successful reconciliation should satisfy the prior urgent request")
				}
			})
		})
	}
}
