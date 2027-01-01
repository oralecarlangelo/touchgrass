//go:build integration && linux

package docker

import (
	"math"
	"os"
	"sync"
	"testing"

	"github.com/docker/docker/client"

	"github.com/oralecarlangelo/touchgrass/internal/procstats"
)

// TestLocalStatsParity is an opt-in read-only drill against a selected
// running container. Run serially on a quiet target with a stable workload.
//
//nolint:paralleltest // Concurrent daemon drills skew the one-second CPU comparison.
func TestLocalStatsParity(t *testing.T) {
	id := os.Getenv("TOUCHGRASS_PARITY_CONTAINER")
	if id == "" {
		t.Skip("set TOUCHGRASS_PARITY_CONTAINER to one local full container id")
	}

	c, err := New()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})

	if c.cli.DaemonHost() != client.DefaultDockerHost {
		t.Fatal("expected a local Docker socket")
	}

	ctx := t.Context()

	var (
		usage procstats.ContainerUsage
		ok    bool
		group sync.WaitGroup
	)
	group.Go(func() {
		usage, ok = procstats.ReadContainerUsage(ctx, id)
	})

	reference, err := c.statsJSON(ctx, id)

	group.Wait()

	if err != nil || !ok {
		t.Fatalf("local counters available=%t daemon error=%v", ok, err)
	}

	got, err := c.snapshot(ctx, id, false, usage)
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("paired CPU %.2f%% / daemon %.2f%%; memory %d / %d; limit %d / %d",
		got.CPUPercent, cpuPercent(reference), got.MemBytes, memUsage(reference),
		got.MemLimit, reference.MemoryStats.Limit)

	if got.MemLimit != reference.MemoryStats.Limit || got.StartedAt.IsZero() {
		t.Fatal("daemon limit or inspection mismatch")
	}

	// The engine and local reader can start on different one-second ticks.
	if math.Abs(got.CPUPercent-cpuPercent(reference)) > 10 ||
		math.Abs(float64(got.MemBytes)-float64(memUsage(reference))) > 16<<20 {
		t.Fatal("check counter parity on a quieter target")
	}

	checkDaemonFallback(t, c, id, usage, got)
}

func checkDaemonFallback(t *testing.T, c *Client, id string, usage procstats.ContainerUsage, got Stats) {
	t.Helper()

	usage.Generation = "replaced"

	fallback, err := c.snapshot(t.Context(), id, false, usage)
	if err != nil || fallback.MemLimit != got.MemLimit || fallback.Restarts != got.Restarts {
		t.Fatalf("daemon fallback failed: %v", err)
	}
}
