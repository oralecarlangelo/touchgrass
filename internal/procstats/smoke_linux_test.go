//go:build integration && linux

package procstats

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestLocalContainer verifies only this test's own Docker cgroup and process.
// Run inside an unprivileged Linux container with --cgroupns=host and its
// default private PID namespace. No socket or host procfs mount is required.
func TestLocalContainer(t *testing.T) {
	t.Parallel()

	group := strings.TrimPrefix(strings.TrimSpace(read("/proc/self/cgroup")), "0::/")

	id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(group), "docker-"), ".scope")
	if !containerID.MatchString(id) {
		t.Skip("requires visible Docker cgroup")
	}

	s := New()
	ids := []string{id}

	first := s.Sample(t.Context(), ids)
	if len(first) == 0 || first[0].ID != id {
		t.Fatal("self accounting unavailable")
	}

	start := time.Now()

	for range 40 {
		s.Sample(t.Context(), ids)
	}

	elapsed := time.Since(start)

	rows, err := s.Processes(t.Context(), id)
	if err != nil && !errors.Is(err, ErrTruncated) {
		t.Fatal(err)
	}

	for _, row := range rows {
		if row.PID == os.Getpid() && row.RSS != nil && row.CPU != nil {
			second := s.Sample(t.Context(), ids)[0]
			if second.CPU == nil || second.Anon == nil {
				t.Fatal("missing second reading")
			}

			t.Logf(
				"%s self CPU, anon memory, PID, RSS. cgroup writes %t, process writes %t. 40 passes %s",
				runtime.GOARCH, second.WriteBPS != nil, row.WriteBPS != nil, elapsed,
			)

			return
		}
	}

	t.Fatal("self process absent")
}
