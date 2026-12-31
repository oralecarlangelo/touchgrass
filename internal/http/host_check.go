package http

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

type hostCheck struct {
	Label     string             `json:"label,omitempty"`
	CheckedAt *time.Time         `json:"checked_at,omitempty"`
	State     string             `json:"state"`
	Counts    map[string]*uint32 `json:"counts,omitempty"`
}

var (
	hostCheckLabel = regexp.MustCompile(`^[A-Za-z][A-Za-z ]{0,47}$`)
	hostCounter    = regexp.MustCompile(`^[a-z][a-z_]{0,47}$`)
)

// Only the trusted local producer supplies labels. Never return arbitrary file
// contents, unknown fields, paths or errors through the security summary.
func readHostCheck(path string, now time.Time) *hostCheck {
	if path == "" {
		return nil
	}

	unavailable := &hostCheck{State: "unavailable"}

	raw, ok := hostCheckBytes(path)
	if !ok {
		return unavailable
	}

	var check hostCheck

	if json.Unmarshal(raw, &check) != nil || !hostCheckLabel.MatchString(check.Label) ||
		check.CheckedAt == nil || check.CheckedAt.After(now) {
		return unavailable
	}

	switch {
	case now.Sub(*check.CheckedAt) >= 35*time.Minute:
		check.State, check.Counts = "stale", nil
	case check.State == "error":
		check.Counts = nil
	case (check.State != "ok" && check.State != "review") || !validHostCounts(check.Counts):
		return unavailable
	}

	return &check
}

func validHostCounts(counts map[string]*uint32) bool {
	if counts == nil || len(counts) > 16 {
		return false
	}

	for name, count := range counts {
		if !hostCounter.MatchString(name) || count == nil {
			return false
		}
	}

	return true
}

func hostCheckBytes(path string) ([]byte, bool) {
	const limit = 4096

	if !filepath.IsAbs(path) {
		return nil, false
	}

	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, false
	}
	defer func() { _ = dir.Close() }()

	file, err := dir.OpenFile(filepath.Base(path), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 || info.Size() > limit {
		return nil, false
	}

	raw, err := io.ReadAll(io.LimitReader(file, limit+1))

	return raw, err == nil && len(raw) <= limit
}
