//go:build linux || darwin

package procstats

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestContainerUsage(t *testing.T) {
	t.Parallel()

	const unlimited = "max"

	tests := []struct {
		name, max string
		wantLimit uint64
	}{
		{name: "unlimited", max: unlimited, wantLimit: 8192},
		{name: "over host memory", max: "12000", wantLimit: 8192},
		{name: "finite", max: "4096", wantLimit: 4096},
		{name: "malformed", max: "?"},
		{name: "missing counter", max: unlimited},
		{name: "restart", max: unlimited},
		{name: "cpu reset", max: unlimited},
		{name: "system reset", max: unlimited},
		{name: "cancelled", max: unlimited},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			fs := fixture(t).fs
			put(t, fs.proc, "meminfo", "MemTotal:  8 kB\n")

			data, ok := fs.containerUsage(ctx, testID, func() {
				if tc.name == "restart" {
					if err := os.Rename(filepath.Join(fs.cg, testGroup), filepath.Join(fs.cg, "old")); err != nil {
						t.Fatal(err)
					}
				}

				if tc.name == "cancelled" {
					cancel()
				}

				put(t, fs.cg, testGroup+"/cpu.stat", "usage_usec 400020\n")
				put(t, fs.proc, "stat", "cpu 300 0 0 300 0 0 0 100 10 2\ncpu0 0\ncpu1 0\n")
				put(t, fs.cg, testGroup+"/memory.current", "500")
				put(t, fs.cg, testGroup+"/memory.max", tc.max)

				if tc.name != "missing counter" {
					put(t, fs.cg, testGroup+"/memory.stat", "inactive_file 150\n")
				}

				if tc.name == "cpu reset" {
					put(t, fs.cg, testGroup+"/cpu.stat", "usage_usec 0\n")
				}

				if tc.name == "system reset" {
					put(t, fs.proc, "stat", "cpu 0 0 0 0 0 0 0 0\ncpu0 0\ncpu1 0\n")
				}
			})
			if ok != (tc.wantLimit != 0) {
				t.Fatalf("available = %v", ok)
			}

			if !ok {
				return
			}

			want := ContainerUsage{
				Generation: data.Generation, CPUUsec: 400000, SystemUsec: 2000000, OnlineCPUs: 2,
				Memory: 500, InactiveFile: 150, Limit: tc.wantLimit,
			}
			if data != want || data.Generation == "" {
				t.Fatalf("bad sample: %+v", data)
			}
		})
	}
}
