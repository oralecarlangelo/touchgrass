//go:build linux || darwin

package procstats

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

const testStat = "1 (agent) R 1 1 1 0 -1 4194304 57 0 0 0 15 5 0 0 20 0 1 0 26028028 1720320 193 18446744073709551615"

func TestProcessIdentity(t *testing.T) {
	t.Parallel()
	s := fixture(t)
	put(t, s.fs.cg, testGroup+"/cgroup.procs", "1\n2\n")
	put(t, s.fs.proc, "1/stat", testStat)
	put(t, s.fs.proc, "1/cgroup", "0::/"+testGroup+"\n")
	put(t, s.fs.proc, "2/stat", testStat)
	put(t, s.fs.proc, "2/cgroup", "0::/other\n")

	a := s.snapshot(t.Context(), testGroup)
	if len(a.processes) != 1 || !a.partial || a.processes[1].written != nil {
		t.Fatal(a)
	}

	p := a.processes[1]

	if float64(*p.rss) != float64(193*os.Getpagesize()) || p.ticks != 20 || p.start != 26028028 || p.name != "agent" {
		t.Fatal(p)
	}

	put(t, s.fs.proc, "1/io", "write_bytes: 1234\n")
	put(t, s.fs.proc, "1/stat", strings.ReplaceAll(testStat, "agent", "bad ) name"))

	b := s.snapshot(t.Context(), testGroup)
	if *b.processes[1].written != 1234 || b.processes[1].name != "unknown" {
		t.Fatal(b)
	}

	b.at = a.at.Add(time.Second)
	b.total = new(uint64(600))

	rows, err := rank(a, b)
	if !errors.Is(err, ErrTruncated) || len(rows) != 1 || rows[0].WriteBPS != nil {
		t.Fatal(rows, err)
	}
}

func TestRank(t *testing.T) {
	t.Parallel()

	now := time.Now()
	a := snapshot{at: now, total: new(uint64(500)), processes: map[int]process{
		1: {start: 1, ticks: 20, written: new(uint64(10))}, 2: {start: 2, ticks: 100}, 3: {start: 10, ticks: 1},
	}}
	b := snapshot{at: now.Add(2 * time.Second), total: new(uint64(900)), processes: map[int]process{
		1: {start: 1, ticks: 140, written: new(uint64(210))}, 2: {start: 2, ticks: 110}, 3: {start: 20, ticks: 150},
	}}

	rows, err := rank(a, b)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}

	if rows[0].PID != 1 || *rows[0].CPU != 30 || *rows[0].WriteBPS != 100 || rows[2].CPU != nil {
		t.Fatal(rows)
	}
}

func TestProcessBudget(t *testing.T) {
	t.Parallel()
	s := fixture(t)

	s.next = time.Now().Add(time.Minute)
	if _, err := s.Processes(t.Context(), testID); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}

	put(t, s.fs.cg, testGroup+"/cgroup.procs", strings.Repeat("1\n", 129))
	put(t, s.fs.proc, "1/stat", testStat)
	put(t, s.fs.proc, "1/cgroup", "0::/"+testGroup+"\n")

	if a := s.snapshot(t.Context(), testGroup); !a.partial {
		t.Fatal(a)
	}
}

func TestLeaderReplacement(t *testing.T) {
	t.Parallel()
	s := fixture(t)
	put(t, s.fs.cg, testGroup+"/cgroup.procs", "1\n")
	put(t, s.fs.proc, "1/stat", testStat)
	put(t, s.fs.proc, "1/cgroup", "0::/"+testGroup+"\n")

	before, err := s.fs.leader(testID)
	if err != nil {
		t.Fatal(err)
	}

	put(t, s.fs.proc, "1/stat", strings.ReplaceAll(testStat, "26028028", "26028030"))

	after, err := s.fs.leader(testID)
	if err != nil || before == after {
		t.Fatal("PID reuse was not detected")
	}

	put(t, s.fs.proc, "1/cgroup", "0::/moved")

	if _, err := s.fs.leader(testID); err == nil {
		t.Error("accepted moved process")
	}
}
