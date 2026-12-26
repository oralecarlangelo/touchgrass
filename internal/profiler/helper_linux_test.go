package profiler

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckPeer(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "profiler.sock")
	addr := &net.UnixAddr{Name: path, Net: "unix"}

	listener, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	}()

	client, err := net.DialUnix("unix", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer closeConn(client)

	peer, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer closeConn(peer)

	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}

	if !authorized(peer, path) {
		t.Fatal("socket owner denied")
	}

	if err := os.Chmod(path, 0o640); err != nil { //nolint:gosec // Deliberately insecure test socket under a private temporary directory.
		t.Fatal(err)
	}

	if authorized(peer, path) {
		t.Fatal("accepted a shared socket")
	}
}

func TestPipeline(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	record := exec.CommandContext(ctx, "/bin/echo", "fe worker")
	script := exec.CommandContext(ctx, "/bin/cat")

	stacks, err := pipeline(record, script, cancel)
	if err != nil || len(stacks) != 1 || stacks[0].Frames[0] != "worker" {
		t.Fatalf("pipeline: %v %v", stacks, err)
	}
}

func TestPipelineFailure(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	record := exec.CommandContext(ctx, "/bin/false")
	script := exec.CommandContext(ctx, "/bin/cat")

	stacks, err := pipeline(record, script, cancel)
	if !errors.Is(err, ErrUnavailable) || len(stacks) != 0 {
		t.Fatalf("failed recorder returned %v %v", stacks, err)
	}
}

func TestPipelineDeadline(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	record := perf(ctx, "5")
	record.Path = "/bin/sleep"
	record.Args[0] = record.Path
	script := perf(ctx)
	script.Path = "/bin/cat"
	script.Args[0] = script.Path

	_, err := pipeline(record, script, cancel)
	if !errors.Is(err, ErrUnavailable) || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("pending process was not canceled: %v", err)
	}
}
