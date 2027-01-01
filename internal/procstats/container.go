package procstats

import (
	"context"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ContainerUsage is a paired Linux cgroup v2 sample for the Docker adapter.
// CPU and system deltas share the same units. Memory includes inactive files.
type ContainerUsage struct {
	Generation   string
	CPUUsec      uint64
	SystemUsec   uint64
	OnlineCPUs   uint32
	Memory       uint64
	InactiveFile uint64
	Limit        uint64
}

// ReadContainerUsage observes one second without asking dockerd to collect
// network, PID and block I/O stats. Unavailable counters require daemon fallback.
func ReadContainerUsage(ctx context.Context, id string) (ContainerUsage, bool) {
	if runtime.GOARCH != "arm64" && runtime.GOARCH != "amd64" {
		return ContainerUsage{}, false
	}

	return local().containerUsage(ctx, id, func() {
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	})
}

func (l layout) containerUsage(ctx context.Context, id string, wait func()) (ContainerUsage, bool) {
	if ctx.Err() != nil || !containerID.MatchString(id) {
		return ContainerUsage{}, false
	}

	group, generation, err := l.resolve(id)
	if err != nil {
		return ContainerUsage{}, false
	}

	dir := filepath.Join(l.cg, group)

	before, ok := l.containerCPU(dir)
	if !ok {
		return ContainerUsage{}, false
	}

	wait()

	if ctx.Err() != nil {
		return ContainerUsage{}, false
	}

	after, ok := l.containerCPU(dir)
	if !ok || before.OnlineCPUs != after.OnlineCPUs ||
		after.CPUUsec < before.CPUUsec || after.SystemUsec <= before.SystemUsec {
		return ContainerUsage{}, false
	}

	after.CPUUsec -= before.CPUUsec
	after.SystemUsec -= before.SystemUsec

	after.Generation = generation
	if !l.readContainerMemory(dir, &after) {
		return ContainerUsage{}, false
	}

	_, current, err := l.resolve(id)

	return after, err == nil && current == generation
}

// Match Docker's first seven aggregate fields and online processor count.
// Linux exposes 100 USER_HZ ticks per second on x86-64 and arm64.
func (l layout) containerCPU(dir string) (ContainerUsage, bool) {
	usage := field(read(filepath.Join(dir, "cpu.stat")), "usage_usec")
	if usage == nil {
		return ContainerUsage{}, false
	}

	stat := read(filepath.Join(l.proc, "stat"))
	first, _, _ := strings.Cut(stat, "\n")

	cols := strings.Fields(first)
	if len(cols) < 8 || cols[0] != "cpu" {
		return ContainerUsage{}, false
	}

	var ticks uint64

	for _, col := range cols[1:8] {
		n, err := strconv.ParseUint(col, 10, 64)
		if err != nil {
			return ContainerUsage{}, false
		}

		ticks += n
	}

	cpus := strings.Count(stat, "\ncpu")
	if cpus <= 0 || cpus > 65535 {
		return ContainerUsage{}, false
	}

	return ContainerUsage{CPUUsec: *usage, SystemUsec: ticks * 10000, OnlineCPUs: uint32(cpus)}, true
}

func (l layout) readContainerMemory(dir string, sample *ContainerUsage) bool {
	usage := number(strings.TrimSpace(read(filepath.Join(dir, "memory.current"))))
	inactive := field(read(filepath.Join(dir, "memory.stat")), "inactive_file")
	totalLine, _, _ := strings.Cut(read(filepath.Join(l.proc, "meminfo")), "\n")

	cols := strings.Fields(totalLine)
	if usage == nil || inactive == nil || len(cols) != 3 || cols[0] != "MemTotal:" || cols[2] != "kB" {
		return false
	}

	kb := number(cols[1])
	if kb == nil || *kb == 0 {
		return false
	}

	limit := *kb * 1024

	maximum := strings.TrimSpace(read(filepath.Join(dir, "memory.max")))
	if maximum != "max" {
		value := number(maximum)
		if value == nil {
			return false
		}

		limit = min(limit, *value)
	}

	sample.Memory = *usage
	sample.InactiveFile = *inactive
	sample.Limit = limit

	return true
}
