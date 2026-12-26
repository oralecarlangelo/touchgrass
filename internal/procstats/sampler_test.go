//go:build linux || darwin

package procstats

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testID    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testGroup = "docker/" + testID
)

func put(tb testing.TB, root, path, body string) {
	tb.Helper()

	dest := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		tb.Fatal(err)
	}

	if err := os.WriteFile(dest, []byte(body), 0o600); err != nil {
		tb.Fatal(err)
	}
}

func fixture(tb testing.TB) *Sampler {
	tb.Helper()

	s := New()
	s.fs = layout{cg: tb.TempDir(), proc: tb.TempDir(), boot: "test"}
	put(tb, s.fs.proc, "stat", "cpu 100 0 0 300 0 0 0 0 10 2\ncpu0 0\ncpu1 0\n")
	put(tb, s.fs.cg, "cgroup.controllers", "cpu memory io")
	put(tb, s.fs.cg, testGroup+"/cpu.stat", "usage_usec 20\n")

	return s
}

func TestSample(t *testing.T) {
	t.Parallel()
	s := fixture(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	put(t, s.fs.cg, testGroup+"/io.stat", "8:0 wbytes=1024 rios=2\n8:1 rios=2 wbytes=300\n")
	put(t, s.fs.cg, testGroup+"/memory.current", "1000\n")
	put(t, s.fs.cg, testGroup+"/memory.stat", "anon 100\nfile 200\n")
	put(t, s.fs.cg, testGroup+"/memory.max", "max\n")
	put(t, s.fs.cg, testGroup+"/memory.events", "oom 3\noom_kill 1\n")

	ids := []string{testID, testID, "../bad"}

	first := s.Sample(t.Context(), ids)
	if len(first) != 1 {
		t.Fatal(first)
	}

	a := first[0]
	if a.CPU != nil || a.WriteBPS != nil || a.Limit != nil ||
		*a.Memory != 1000 || *a.Anon != 100 || *a.Cache != 200 || *a.OOM != 3 {
		t.Fatal(a)
	}

	now = now.Add(time.Minute)

	put(t, s.fs.cg, testGroup+"/cpu.stat", "usage_usec 30000020\n")
	put(t, s.fs.cg, testGroup+"/io.stat", "8:1 wbytes=3300\n8:0 wbytes=1024\n")

	b := s.Sample(t.Context(), ids)[0]
	if *b.CPU != 25 || *b.WriteBPS != 50 {
		t.Fatal(b)
	}

	now = now.Add(time.Minute)

	put(t, s.fs.cg, testGroup+"/cpu.stat", "usage_usec 10\n")
	put(t, s.fs.cg, testGroup+"/io.stat", "8:1 wbytes=99999\n")

	c := s.Sample(t.Context(), ids)[0]
	if c.WriteBPS != nil || c.CPU != nil {
		t.Fatal(c)
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()

	s := fixture(t)
	for _, bad := range []string{"host:other", "a", "../" + testID, strings.ToUpper(testID)} {
		if _, _, err := s.fs.resolve(bad); err == nil {
			t.Fatal(bad)
		}
	}

	put(t, s.fs.cg, "system.slice/docker.service/cpu.stat", "usage_usec 100")

	if got := s.Sample(t.Context(), nil); len(got) != 1 || got[0].ID != "host:docker" {
		t.Fatal(got)
	}

	target := filepath.Join(s.fs.cg, "system.slice", "containerd.service")
	if err := os.Symlink(filepath.Join(s.fs.cg, testGroup), target); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.fs.resolve("host:containerd"); err == nil {
		t.Fatal("accepted symlink")
	}

	_, gen, err := s.fs.resolve(testID)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(filepath.Join(s.fs.cg, testGroup), filepath.Join(s.fs.cg, "replaced")); err != nil {
		t.Fatal(err)
	}

	put(t, s.fs.cg, "system.slice/docker-"+testID+".scope/cpu.stat", "usage_usec 100")

	_, next, err := s.fs.resolve(testID)
	if err != nil || gen == next {
		t.Fatal("reused generation", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if got := s.Sample(ctx, []string{testID}); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestWriteCoverage(t *testing.T) {
	t.Parallel()
	s := fixture(t)

	path := filepath.Join(s.fs.cg, testGroup, "io.stat")
	if deviceWrites(path) != nil {
		t.Fatal("missing file reported as idle")
	}

	put(t, s.fs.cg, testGroup+"/io.stat", "")

	if got := deviceWrites(path); got == nil || len(got) != 0 {
		t.Fatal("idle controller reported as unsupported")
	}

	put(t, s.fs.cg, testGroup+"/io.stat", "8:3 wbytes=broken")

	if deviceWrites(path) != nil {
		t.Fatal("invalid counter reported as idle")
	}
}
