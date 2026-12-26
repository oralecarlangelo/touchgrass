// Package procstats reads Linux cgroup v2 and procfs counters without invoking Docker.
package procstats

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// ErrUnavailable, ErrBusy and ErrTruncated classify failed and partial snapshots.
var (
	ErrUnavailable = errors.New("local process accounting unavailable")
	ErrBusy        = errors.New("process sampling busy")
	ErrTruncated   = errors.New("partial process coverage")
)

var (
	containerID = regexp.MustCompile("^[0-9a-f]{64}$")
	hostIDs     = []string{"host:docker", "host:containerd", "host:touchgrass"}
)

type layout struct{ cg, proc, boot string }

func local() layout {
	if runtime.GOOS != "linux" {
		return layout{}
	}

	const cg = "/sys/fs/cgroup"
	if _, err := os.Stat(cg + "/cgroup.controllers"); err != nil {
		return layout{}
	}

	return layout{cg: cg, proc: "/proc", boot: strings.TrimSpace(read("/proc/sys/kernel/random/boot_id"))}
}

// Resolve returns a relative cgroup v2 path and opaque identity for a local target.
// Only conventional Docker layouts and the named daemon units are eligible.
func Resolve(id string) (relative, generation string, err error) {
	return local().resolve(id)
}

// Generation identifies an instance of a cgroup across host boots and replacements.
func Generation(id string) (string, error) {
	_, gen, err := Resolve(id)
	return gen, err
}

func (l layout) resolve(id string) (string, string, error) {
	if l.boot == "" {
		return "", "", ErrUnavailable
	}

	for _, host := range hostIDs {
		if id == host {
			return l.lookup("system.slice", strings.TrimPrefix(host, "host:")+".service")
		}
	}

	if !containerID.MatchString(id) {
		return "", "", ErrUnavailable
	}

	rel, gen, err := l.lookup("system.slice", "docker-"+id+".scope")
	if err == nil {
		return rel, gen, nil
	}

	return l.lookup("docker", id)
}

func (l layout) lookup(parent, leaf string) (string, string, error) {
	// Neither a symlink nor a non-directory can identify a cgroup.
	base := filepath.Join(l.cg, parent)

	dir, err := os.Lstat(base)
	if err != nil || !dir.IsDir() {
		return "", "", ErrUnavailable
	}

	info, err := os.Lstat(filepath.Join(base, leaf))
	if err != nil || !info.IsDir() {
		return "", "", ErrUnavailable
	}

	ino := inode(info)
	if ino == 0 {
		return "", "", ErrUnavailable
	}

	hash := sha256.Sum256([]byte(l.boot + ":" + strconv.FormatUint(ino, 10)))

	return filepath.Join(parent, leaf), hex.EncodeToString(hash[:16]), nil
}

// read accepts only fixed kernel filenames under verified cgroups or decimal PIDs.
// Missing, denied, or oversized files yield unknown readings.
func read(path string) string {
	data, _ := load(path)
	return data
}

func load(path string) (string, bool) {
	const limit = 64 << 10

	f, err := os.Open(path) //nolint:gosec // Fixed kernel filenames below validated cgroup names and decimal PIDs.
	if err != nil {
		return "", false
	}

	data, err := io.ReadAll(io.LimitReader(f, limit+1))

	closeErr := f.Close()
	if err != nil || closeErr != nil || len(data) > limit {
		return "", false
	}

	return string(data), true
}

// Leader pins the longest-lived visible member to a PID and start tick.
// A process replacement inside a persistent systemd unit changes this token.
func Leader(id string) (string, error) {
	return local().leader(id)
}

func (l layout) leader(id string) (string, error) {
	group, gen, err := l.resolve(id)
	if err != nil {
		return "", err
	}

	members := strings.Fields(read(filepath.Join(l.cg, group, "cgroup.procs")))
	if len(members) == 0 || len(members) > maxProcesses {
		return "", ErrUnavailable
	}

	var (
		first  uint64
		oldest int
	)

	for _, raw := range members {
		pid, err := strconv.Atoi(raw)
		if err != nil || pid <= 0 {
			return "", ErrUnavailable
		}

		p, ok := l.process(pid, group)
		if !ok {
			return "", ErrUnavailable
		}

		if oldest == 0 || p.start < first || (p.start == first && pid < oldest) {
			oldest, first = pid, p.start
		}
	}

	return gen + ":" + strconv.Itoa(oldest) + ":" + strconv.FormatUint(first, 10), nil
}
