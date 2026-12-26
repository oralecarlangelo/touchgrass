//go:build integration

package profiler

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/procstats"
)

// TestOwnCgroupProfile is opt-in for an isolated Linux fixture only.
// It accepts no target ID and only observes the test's own container.
func TestOwnCgroupProfile(t *testing.T) {
	t.Parallel()

	if os.Getenv("TG_TEST_OWN_PROFILE") != "1" {
		t.Skip("requires a disposable Linux profiling fixture")
	}

	membership, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Fatal(err)
	}

	group := strings.TrimSpace(strings.TrimPrefix(string(membership), "0::/"))
	id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(group), "docker-"), ".scope")

	path, gen, err := procstats.Resolve(id)
	if err != nil || path != group {
		t.Fatal("fixture needs the host cgroup namespace and a supported Docker layout")
	}

	if !available(path) {
		t.Fatal("perf event probe unavailable")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 21*time.Second)
	defer cancel()

	go profileFixtureLoop(ctx)

	rows, err := respond(ctx, request{ID: id, Generation: gen})
	if err != nil || len(rows) == 0 {
		t.Fatal("failed to obtain profile", err)
	}

	total, named := 0, 0
	for _, row := range rows {
		total += row.Count
		for _, frame := range row.Frames {
			if strings.Contains(frame, "TestPeerWorkload") {
				t.Fatal("observed another cgroup")
			}

			if strings.Contains(frame, "profileFixtureLoop") {
				named += row.Count
				break
			}
		}
	}

	t.Logf("samples %d, fixture frames %d", total, named)

	if named*100 < total*80 {
		t.Fatal("hot function not identified")
	}
}

func profileFixtureLoop(ctx context.Context) {
	done := ctx.Done()

	var count uint64

	for {
		select {
		case <-done:
			runtime.KeepAlive(count)
			return
		default:
			count++
		}
	}
}

// TestPeerWorkload supplies a distinct symbol in a separate disposable target.
func TestPeerWorkload(t *testing.T) {
	t.Parallel()

	if os.Getenv("TG_TEST_PEER") != "1" {
		t.Skip("only used as the isolation fixture")
	}

	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()

	var count uint64

	for {
		select {
		case <-timer.C:
			t.Logf("peer iterations %d", count)
			return
		default:
			count++
		}
	}
}
