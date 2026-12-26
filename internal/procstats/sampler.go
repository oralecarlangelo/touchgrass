package procstats

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// Sampler keeps one baseline per live cgroup. Process snapshots are never persisted.
type Sampler struct {
	fs       layout
	now      func() time.Time
	mu       sync.Mutex
	previous map[string]counters
	drill    sync.Mutex
	next     time.Time
}

type counters struct {
	at     time.Time
	cpu    *uint64
	writes map[string]uint64
}

// New binds to the local Linux controller and process namespaces when visible.
func New() *Sampler { return &Sampler{fs: local(), now: time.Now} }

// Sample collects container targets from the local inventory and visible daemon units.
func (s *Sampler) Sample(ctx context.Context, ids []string) []model.ResourceSample {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()

	rows := make([]model.ResourceSample, 0, len(ids)+len(hostIDs))
	if s.fs.boot == "" || ctx.Err() != nil {
		return rows
	}

	cpus := strings.Count(read(filepath.Join(s.fs.proc, "stat")), "\ncpu")

	next := make(map[string]counters, len(ids))
	for _, id := range append(slices.Clip(ids), hostIDs...) {
		if ctx.Err() != nil {
			return rows
		}

		group, gen, err := s.fs.resolve(id)
		if err != nil {
			continue
		}

		if _, seen := next[gen]; seen {
			continue
		}

		row := model.ResourceSample{ID: id, Generation: gen, At: now.UTC()}
		row.Name, _ = strings.CutPrefix(id, "host:")
		curr := sample(filepath.Join(s.fs.cg, group), &row)
		curr.at = now

		if _, check, err := s.fs.resolve(id); err != nil || check != gen {
			continue
		}

		curr.rates(s.previous[gen], &row, cpus)
		next[gen] = curr

		rows = append(rows, row)
	}

	s.previous = next

	return rows
}

func sample(dir string, row *model.ResourceSample) counters {
	stat := read(filepath.Join(dir, "memory.stat"))
	row.Anon = field(stat, "anon")
	row.Cache = field(stat, "file")
	row.Memory = number(strings.TrimSpace(read(filepath.Join(dir, "memory.current"))))
	row.Limit = number(strings.TrimSpace(read(filepath.Join(dir, "memory.max"))))
	row.OOM = field(read(filepath.Join(dir, "memory.events")), "oom")

	return counters{
		cpu:    field(read(filepath.Join(dir, "cpu.stat")), "usage_usec"),
		writes: deviceWrites(filepath.Join(dir, "io.stat")),
	}
}

func (c counters) rates(prev counters, row *model.ResourceSample, cpus int) {
	elapsed := c.at.Sub(prev.at)
	if elapsed <= 0 || elapsed > 2*time.Minute {
		return
	}

	if cpus > 0 {
		row.CPU = delta(c.cpu, prev.cpu, elapsed.Seconds()*1e6*float64(cpus)/100)
	}

	if c.writes == nil || prev.writes == nil {
		return
	}

	var total float64

	for dev, w := range prev.writes {
		current, ok := c.writes[dev]
		if !ok || current < w {
			return
		}

		total += float64(current - w)
	}

	for dev, w := range c.writes {
		if _, exists := prev.writes[dev]; !exists {
			total += float64(w)
		}
	}

	row.WriteBPS = new(total / elapsed.Seconds())
}

func delta(current, prior *uint64, denominator float64) *float64 {
	if current == nil || prior == nil || *current < *prior || denominator <= 0 {
		return nil
	}

	return new(float64(*current-*prior) / denominator)
}

func number(s string) *uint64 {
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil
	}

	return &v
}

func field(data, key string) *uint64 {
	for line := range strings.Lines(data) {
		if val, ok := strings.CutPrefix(line, key+" "); ok {
			return number(strings.TrimSpace(val))
		}
	}

	return nil
}

func deviceWrites(path string) map[string]uint64 {
	// A readable io.stat can have no rows before the first attributed I/O.
	data, ok := load(path)
	if !ok {
		return nil
	}

	values := make(map[string]uint64)

	for line := range strings.Lines(data) {
		cols := strings.Fields(line)
		if len(cols) < 2 {
			return nil
		}

		var w *uint64

		for _, part := range cols[1:] {
			if val, ok := strings.CutPrefix(part, "wbytes="); ok {
				w = number(val)
			}
		}

		if w == nil {
			return nil
		}

		values[cols[0]] = *w
	}

	return values
}
