package procstats

import (
	"cmp"
	"context"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const maxProcesses = 128

type process struct {
	name    string
	start   uint64
	ticks   uint64
	written *uint64
	rss     *uint64
}

type snapshot struct {
	at        time.Time
	total     *uint64
	processes map[int]process
	partial   bool
}

// Processes measures one live target for one second. The five-second gate is
// shared across all callers to avoid unbounded concurrent procfs walks.
func (s *Sampler) Processes(ctx context.Context, id string) ([]model.ResourceProcess, error) {
	if !s.drill.TryLock() {
		return nil, ErrBusy
	}
	defer s.drill.Unlock()

	if s.now().Before(s.next) {
		return nil, ErrBusy
	}

	group, gen, err := s.fs.resolve(id)
	if err != nil {
		return nil, err
	}

	s.next = s.now().Add(5 * time.Second)

	a := s.snapshot(ctx, group)
	if len(a.processes) == 0 {
		return nil, ErrUnavailable
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(time.Second):
	}

	b := s.snapshot(ctx, group)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if _, next, err := s.fs.resolve(id); err != nil || gen != next {
		return nil, ErrUnavailable
	}

	return rank(a, b)
}

func rank(a, b snapshot) ([]model.ResourceProcess, error) {
	rows := make([]model.ResourceProcess, 0, len(b.processes))

	seconds := b.at.Sub(a.at).Seconds()
	if seconds <= 0 || len(b.processes) == 0 {
		return nil, ErrUnavailable
	}

	var ticks float64
	if a.total != nil && b.total != nil && *b.total > *a.total {
		ticks = float64(*b.total-*a.total) / 100
	}

	for pid, current := range b.processes {
		row := model.ResourceProcess{PID: pid, Name: current.name, RSS: current.rss}
		if prev, ok := a.processes[pid]; ok && prev.start == current.start {
			row.CPU = delta(&current.ticks, &prev.ticks, ticks)
			row.WriteBPS = delta(current.written, prev.written, seconds)
		}

		rows = append(rows, row)
	}

	slices.SortFunc(rows, func(x, y model.ResourceProcess) int {
		return cmp.Or(
			cmp.Compare(score(y.CPU), score(x.CPU)),
			cmp.Compare(score(y.WriteBPS), score(x.WriteBPS)),
			cmp.Compare(x.PID, y.PID),
		)
	})

	if a.partial || b.partial {
		return rows, ErrTruncated
	}

	return rows, nil
}

func score(v *float64) float64 {
	if v == nil {
		return -1
	}

	return *v
}

func (s *Sampler) snapshot(ctx context.Context, group string) snapshot {
	snap := snapshot{at: s.now(), total: cpuTicks(read(filepath.Join(s.fs.proc, "stat"))), processes: make(map[int]process)}
	dir := filepath.Join(s.fs.cg, group)

	events := read(filepath.Join(dir, "cgroup.stat"))
	if n := field(events, "nr_descendants"); n != nil && *n > 0 {
		snap.partial = true
	}

	remaining := maxProcesses
	for raw := range strings.Lines(read(filepath.Join(dir, "cgroup.procs"))) {
		if remaining == 0 || ctx.Err() != nil {
			snap.partial = true
			break
		}

		remaining--

		pid, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || pid <= 0 {
			snap.partial = true
			continue
		}

		p, ok := s.fs.process(pid, group)
		if !ok {
			snap.partial = true
			continue
		}

		snap.processes[pid] = p
	}

	return snap
}

// Use the aggregate tick delta rather than hardcoding USER_HZ. Guest ticks
// are already accounted for in the user and nice fields.
func cpuTicks(data string) *uint64 {
	line, _, _ := strings.Cut(data, "\n")

	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return nil
	}

	var ticks uint64

	for _, val := range fields[1:9] {
		n := number(val)
		if n == nil || *n > math.MaxUint64-ticks {
			return nil
		}

		ticks += *n
	}

	return &ticks
}

func (l layout) process(pid int, group string) (process, bool) {
	dir := filepath.Join(l.proc, strconv.Itoa(pid))
	stat := filepath.Join(dir, "stat")
	member := filepath.Join(dir, "cgroup")
	expected := "0::/" + group

	first, ok := parseStat(read(stat))
	if !ok || strings.TrimSpace(read(member)) != expected {
		return process{}, false
	}

	written := field(read(filepath.Join(dir, "io")), "write_bytes:")

	current, ok := parseStat(read(stat))
	if !ok || first.start != current.start || strings.TrimSpace(read(member)) != expected {
		return process{}, false
	}

	current.written = written

	return current, true
}

var safeName = regexp.MustCompile("^[A-Za-z0-9_.+-]{1,15}$")

func parseStat(data string) (process, bool) {
	// comm is parenthesized and can contain spaces and right parentheses.
	start, end := strings.IndexByte(data, '('), strings.LastIndexByte(data, ')')
	if start < 0 || end <= start {
		return process{}, false
	}

	fields := strings.Fields(data[end+1:])
	// The first field after comm is #3. utime, stime, starttime and rss are
	// fields 14, 15, 22 and 24 respectively.
	if len(fields) < 22 {
		return process{}, false
	}

	user, system, started := number(fields[11]), number(fields[12]), number(fields[19])
	if user == nil || system == nil || started == nil || *user > math.MaxUint64-*system {
		return process{}, false
	}

	p := process{start: *started, name: data[start+1 : end], ticks: *user + *system}
	if !safeName.MatchString(p.name) {
		p.name = "unknown"
	}

	pageSize := os.Getpagesize()
	if pageSize <= 0 {
		return p, true
	}

	page := uint64(pageSize)
	if pages := number(fields[21]); pages != nil && *pages <= math.MaxUint64/page {
		p.rss = new(*pages * page)
	}

	return p, true
}
