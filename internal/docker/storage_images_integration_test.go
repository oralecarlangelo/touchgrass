//go:build integration

package docker

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
)

// TestStorageImageParity reads a local daemon without changing images or tags.
//
//nolint:paralleltest // The drill compares two consecutive live daemon snapshots.
func TestStorageImageParity(t *testing.T) {
	if os.Getenv("TOUCHGRASS_DOCKER_DF_INVENTORY") != "1" {
		t.Skip("opt in to the read-only inventory comparison")
	}

	c, err := New()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := c.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()

	info, err := c.DaemonInfo(ctx)
	if err != nil || !c.CanShareImages() {
		t.Fatalf("unsupported Docker host, engine %s API %s err %v", info.ServerVersion, c.cli.ClientVersion(), err)
	}

	start := time.Now()

	all, err := c.Images(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("independent list images=%d duration=%v", len(all), time.Since(start))
	time.Sleep(2 * time.Second)

	start = time.Now()

	usage, err := c.cli.DiskUsage(ctx, types.DiskUsageOptions{Types: []types.DiskUsageObject{types.ImageObject}})
	if err != nil {
		t.Fatal(err)
	}

	images := c.inventoryFromLayers(ctx, usage.Images)
	t.Logf("shared list images=%d duration=%v", len(images), time.Since(start))

	if images == nil || !reflect.DeepEqual(all, images) {
		t.Fatal("inventory requires independent fallback or changed during comparison")
	}
}
