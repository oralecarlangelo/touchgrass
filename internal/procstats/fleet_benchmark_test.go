//go:build linux || darwin

package procstats

import (
	"fmt"
	"testing"
	"time"
)

// BenchmarkFleet40 exercises the full inventory pass against 40 temporary
// cgroups. Five lack I/O and memory controller files. CPU counters advance
// by a fixed delta from the same baseline in each measurement.
// Synthetic files measure reader overhead, not kernel accounting or SQLite.
func BenchmarkFleet40(b *testing.B) {
	s := fixture(b)
	now := time.Now()
	s.now = func() time.Time { return now }

	ids := prepareFleet(b, s)
	baseline := s.previous
	now = now.Add(time.Minute)

	check := s.Sample(b.Context(), ids)
	if len(check) != len(ids) {
		b.Fatal("fixture inventory mismatch")
	}

	for i, row := range check {
		if row.CPU == nil || *row.CPU != 25 {
			b.Fatal("CPU delta unavailable")
		}

		if i%8 == 0 {
			if row.Memory != nil || row.WriteBPS != nil {
				b.Fatal("missing values reported as known")
			}
		} else if row.WriteBPS == nil || *row.WriteBPS != 100 {
			b.Fatal("write delta unavailable")
		}
	}

	b.ReportAllocs()

	for b.Loop() {
		s.previous = baseline

		s.Sample(b.Context(), ids)
	}
}

func prepareFleet(b *testing.B, s *Sampler) []string {
	b.Helper()

	ids := make([]string, 40)
	for i := range ids {
		id := fmt.Sprintf("%064x", i)
		ids[i] = id
		dir := "system.slice/docker-" + id + ".scope/"
		put(b, s.fs.cg, dir+"cpu.stat", "usage_usec 100\nuser_usec 80\nsystem_usec 20\n")

		if i%8 == 0 {
			continue
		}

		put(b, s.fs.cg, dir+"memory.current", "123456\n")
		put(b, s.fs.cg, dir+"memory.max", "10000000\n")
		put(b, s.fs.cg, dir+"memory.events", "low 0\nhigh 0\nmax 0\noom 0\noom_kill 0\n")
		put(b, s.fs.cg, dir+"memory.stat", "anon 1234\nfile 4567\nkernel 1212\n")
		put(b, s.fs.cg, dir+"io.stat", "8:0 rbytes=1000 wbytes=100 rios=10 wios=2\n8:1 rbytes=3000 wbytes=400 rios=50 wios=9\n")
	}

	s.Sample(b.Context(), ids)

	for i, id := range ids {
		dir := "system.slice/docker-" + id + ".scope/"
		put(b, s.fs.cg, dir+"cpu.stat", "usage_usec 30000100\n")

		if i%8 != 0 {
			put(b, s.fs.cg, dir+"io.stat", "8:0 wbytes=6100\n8:1 wbytes=400\n")
		}
	}

	return ids
}
