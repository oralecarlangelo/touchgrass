package docker

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"

	"github.com/oralecarlangelo/touchgrass/internal/procstats"
)

func TestStatsRequestsDiskOnlyForManagedContainers(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		disk      bool
		response  string
		wantDisk  int64
		wantError bool
	}{
		{name: "managed", disk: true, response: `{"RestartCount":3,"SizeRw":79}`, wantDisk: 79},
		{name: "observed", response: `{"RestartCount":3}`},
		{name: "missing size is not zero", disk: true, response: `{"RestartCount":3}`, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := statsClient(t, tc.disk, tc.response)

			got, err := c.Stats(t.Context(), "example", tc.disk)
			if (err != nil) != tc.wantError {
				t.Fatalf("Stats error = %v", err)
			}

			if !tc.wantError && (got.CPUPercent != 40 || got.MemLimit != 1024) {
				t.Errorf("unexpected cpu or memory limit: %+v", got)
			}
			if !tc.wantError && (got.MemBytes != 123 || got.Restarts != 3 || got.DiskBytes != tc.wantDisk) {
				t.Errorf("unexpected stats: %+v", got)
			}
		})
	}
}

func statsClient(t *testing.T, disk bool, response string) *Client {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		body := statsPayload

		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/example/stats"):
			if r.URL.Query().Get("stream") != "0" {
				t.Errorf("expected nonstreaming request: %s", r.URL)
			}
		case strings.HasSuffix(r.URL.Path, "/containers/example/json"):
			if (r.URL.Query().Get("size") == "1") != disk {
				t.Errorf("unexpected disk request: %s", r.URL)
			}

			body = response
		default:
			t.Errorf("unexpected request: %s", r.URL)
		}

		if _, err := io.WriteString(w, body); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	engine, err := client.NewClientWithOpts(
		client.WithHost("tcp://"+server.Listener.Addr().String()),
		client.WithVersion("1.48"),
	)
	if err != nil {
		t.Fatal(err)
	}

	c := Client{cli: engine, guard: newRequestGuard(requestGuardConfig{MaxConcurrent: 1})}

	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})

	return &c
}

func TestCPUPercent(t *testing.T) {
	t.Parallel()

	base := statsSample{}
	base.CPUStats.CPUUsage.TotalUsage = 200
	base.PreCPUStats.CPUUsage.TotalUsage = 100
	base.CPUStats.SystemUsage = 2000
	base.PreCPUStats.SystemUsage = 1000
	base.CPUStats.OnlineCPUs = 4

	tests := []struct {
		name     string
		mutate   func(*statsSample)
		expected float64
	}{
		{
			name:     "standard four cpu",
			mutate:   func(*statsSample) {},
			expected: 40,
		},
		{
			name: "zero system delta",
			mutate: func(s *statsSample) {
				s.CPUStats.SystemUsage = s.PreCPUStats.SystemUsage
			},
			expected: 0,
		},
		{
			name: "percpu fallback",
			mutate: func(s *statsSample) {
				s.CPUStats.OnlineCPUs = 0
				s.CPUStats.CPUUsage.PercpuUsage = []uint64{1, 1}
			},
			expected: 20,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stats := base
			tt.mutate(&stats)

			if got := cpuPercent(stats); got != tt.expected {
				t.Errorf("cpuPercent() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestMemUsage(t *testing.T) {
	t.Parallel()

	const mib = 1048576

	tests := []struct {
		name     string
		usage    uint64
		stats    map[string]uint64
		expected uint64
	}{
		{
			name:     "cgroup v2 subtracts inactive file",
			usage:    170 * mib,
			stats:    map[string]uint64{"inactive_file": 25 * mib},
			expected: 145 * mib,
		},
		{
			name:     "cgroup v1 falls back to total",
			usage:    170 * mib,
			stats:    map[string]uint64{"total_inactive_file": 25 * mib},
			expected: 145 * mib,
		},
		{
			name:     "no cache reports raw usage",
			usage:    170 * mib,
			stats:    map[string]uint64{},
			expected: 170 * mib,
		},
		{
			name:     "oversized cache clamps to zero",
			usage:    10 * mib,
			stats:    map[string]uint64{"inactive_file": 25 * mib},
			expected: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stats statsSample

			stats.MemoryStats.Usage = tt.usage
			stats.MemoryStats.Stats.InactiveFile = tt.stats["inactive_file"]
			stats.MemoryStats.Stats.TotalInactiveFile = tt.stats["total_inactive_file"]

			if got := memUsage(stats); got != tt.expected {
				t.Errorf("memUsage() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestStartedAt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		raw      string
		expected bool
	}{
		{name: "valid rfc3339", raw: "2026-09-21T10:00:00Z", expected: true},
		{name: "garbage tolerated", raw: "not-a-time", expected: false},
		{name: "empty tolerated", raw: "", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var info container.InspectResponse

			info.ContainerJSONBase = &container.ContainerJSONBase{
				State: &container.State{StartedAt: tt.raw},
			}

			got := startedAt(info)

			if tt.expected && got.IsZero() {
				t.Errorf("startedAt(%q) is zero, want parsed time", tt.raw)
			}

			if !tt.expected && !got.IsZero() {
				t.Errorf("startedAt(%q) = %v, want zero time", tt.raw, got)
			}

			if tt.expected && got.Year() != 2026 {
				t.Errorf("startedAt(%q) = %v, want 2026", tt.raw, got)
			}
		})
	}
}

func TestShortID(t *testing.T) {
	t.Parallel()

	if got := shortID("aaaabbbbccccddddeeee"); got != "aaaabbbbcccc" {
		t.Errorf("shortID() = %q, want truncated", got)
	}

	if got := shortID("abc"); got != "abc" {
		t.Errorf("shortID() = %q, want abc", got)
	}
}

const statsPayload = `{
  "id":"sample","name":"demo",
  "cpu_stats":{"cpu_usage":{"total_usage":200},"system_cpu_usage":2000,"online_cpus":4},
  "precpu_stats":{"cpu_usage":{"total_usage":100},"system_cpu_usage":1000},
  "networks":{"eth0":{"rx_bytes":8841,"tx_bytes":1234}},
  "blkio_stats":{"io_service_bytes_recursive":[{"major":1,"minor":0,"op":"read","value":2048}]},
  "memory_stats":{"usage":150,"limit":1024,"stats":{
    "active_anon":1000,"inactive_anon":20,"file":501,"anon":45,"shmem":3,
    "file_mapped":0,"file_dirty":1,"file_writeback":1,"inactive_file":27,
    "active_file":22,"pgfault":123,"pgmajfault":1,"pgrefill":8,"pgscan":0,
    "kernel_stack":8,"pagetables":22,"sock":34,"slab_reclaimable":15,"slab_unreclaimable":13
  }}
}`

func BenchmarkDecodeStats(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		var sample statsSample
		if err := json.NewDecoder(strings.NewReader(statsPayload)).Decode(&sample); err != nil {
			b.Fatal(err)
		}

		if cpuPercent(sample) != 40 || memUsage(sample) != 123 || sample.MemoryStats.Limit != 1024 {
			b.Fatal("incorrect stats")
		}
	}
}

func TestReplacedGenerationFallsBackToDocker(t *testing.T) {
	t.Parallel()

	c := statsClient(t, true, `{"RestartCount":3,"SizeRw":79}`)
	stale := procstats.ContainerUsage{Generation: "replaced", Memory: 500}

	got, err := c.snapshot(t.Context(), "example", true, stale)
	if err != nil {
		t.Fatal(err)
	}

	want := Stats{CPUPercent: 40, MemBytes: 123, MemLimit: 1024, DiskBytes: 79, Restarts: 3}
	if got != want {
		t.Fatalf("unexpected daemon fallback: %+v", got)
	}
}
