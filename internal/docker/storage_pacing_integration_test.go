//go:build integration

package docker

import (
	"context"
	"os"
	"testing"

	"github.com/docker/docker/api/types"
)

func TestStorageSizingIntegration(t *testing.T) {
	if os.Getenv("DOCKER_HOST") == "" {
		t.Skip("requires a local Docker test host")
	}

	c, err := New()
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), StoragePartTimeout)
	defer cancel()

	reader := pacedStorage{storageEngine: c.cli}
	usage, err := reader.DiskUsage(ctx, types.DiskUsageOptions{Types: []types.DiskUsageObject{types.ContainerObject}})
	if err != nil {
		t.Fatal(err)
	}

	for _, row := range usage.Containers {
		if row.ID == "" || row.Names == nil {
			t.Fatal("invalid sized container")
		}
	}

	t.Logf("sized %d containers", len(usage.Containers))
}
