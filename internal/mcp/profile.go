package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
)

var (
	slug     = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$")
	errUsage = errors.New("usage: touchgrass-mcp [--check] | --list-profiles | --profile NAME [--init | --pair INSTALLATION_ID GRANT_ID | --check]")
)

const (
	profileFlag = "--profile"
	listFlag    = "--list-profiles"
	checkFlag   = "--check"
	initFlag    = "--init"
	pairFlag    = "--pair"
	socketName  = "tools.sock"
)

type profile struct {
	dir, name string
	pin       binding
}

// Execute binds the process to one operator-selected profile.
func Execute(ctx context.Context, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	base := filepath.Join(home, ".config", "touchgrass")
	if len(args) == 0 || len(args) == 1 && (args[0] == checkFlag || args[0] == "-check") {
		return profile{dir: base}.run(ctx, len(args) > 0)
	}

	if len(args) == 1 && args[0] == listFlag {
		return listProfiles(base)
	}

	if len(args) < 2 || args[0] != profileFlag || !slug.MatchString(args[1]) {
		return errUsage
	}

	p := profile{name: args[1], dir: filepath.Join(base, "profiles", args[1])}

	return p.execute(ctx, args[2:])
}

func (p profile) execute(ctx context.Context, args []string) error {
	switch len(args) {
	case 0:
		if err := p.prepare(false); err != nil {
			return err
		}

		return p.run(ctx, false)
	case 1:
		switch args[0] {
		case initFlag:
			return p.prepare(true)
		case checkFlag:
			if err := p.prepare(false); err != nil {
				return err
			}

			return p.run(ctx, true)
		}
	case 3:
		if args[0] == pairFlag {
			if err := p.prepare(false); err != nil {
				return err
			}

			values := [3]string(args)

			return p.pair(ctx, values[1], values[2])
		}
	}

	return errUsage
}

func owned(path string, kind, mode os.FileMode) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Type() != kind || info.Mode().Perm() != mode {
		return false
	}

	stat, ok := info.Sys().(*syscall.Stat_t)

	return ok && int(stat.Uid) == os.Getuid() && (kind != 0 || stat.Nlink == 1)
}

func parents(base string, create bool) error {
	config := filepath.Dir(base)
	if create {
		if err := os.Mkdir(config, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}

	info, err := os.Lstat(config)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o022 != 0 || !owned(config, os.ModeDir, info.Mode().Perm()) {
		return errors.New("unsafe ~/.config directory")
	}

	for _, path := range []string{base, filepath.Join(base, "profiles")} {
		if err := privateDir(path, create); err != nil {
			return err
		}
	}

	return nil
}

func privateDir(path string, create bool) error {
	if create {
		if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}

	if !owned(path, os.ModeDir, 0o700) {
		return errors.New("missing or unsafe profile directory, use --profile NAME --init and mode 0700")
	}

	return nil
}

func (p profile) prepare(create bool) error {
	maxLen := 103
	if runtime.GOOS == "linux" {
		maxLen = 107
	}

	if len(filepath.Join(p.dir, socketName)) > maxLen {
		return errors.New("profile socket path too long, choose a shorter profile name")
	}

	if err := parents(filepath.Dir(filepath.Dir(p.dir)), create); err != nil {
		return err
	}

	return privateDir(p.dir, create)
}

func listProfiles(base string) error {
	if err := parents(base, false); err != nil {
		return err
	}

	root := filepath.Join(base, "profiles")

	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if !slug.MatchString(entry.Name()) || !entry.IsDir() {
			continue
		}

		p := profile{name: entry.Name(), dir: filepath.Join(root, entry.Name())}
		if p.prepare(false) != nil || p.load() != nil {
			fmt.Println(p.name, "unpaired or unavailable")
			continue
		}

		fmt.Println(p.name, "offline, unverified", strings.TrimSpace(p.pin.summary()))
	}

	return nil
}
