package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const (
	backupRawMinimum     = 3
	backupArchiveDelay   = 48 * time.Hour
	backupArchiveSuffix  = ".zst"
	backupChecksumSuffix = ".sha256"
)

// BackupStorage returns cached counts. HTTP requests never scan the backup directory.
func (m *Maintenance) BackupStorage() *model.BackupStorage {
	m.mu.RLock()
	defer m.mu.RUnlock()

	summary := m.inventory

	return &summary
}

func backupTime(name string) (time.Time, bool) {
	stamp, ok := strings.CutPrefix(name, "touchgrass-")
	if !ok {
		return time.Time{}, false
	}

	stamp, ok = strings.CutSuffix(stamp, ".db")
	if !ok {
		return time.Time{}, false
	}

	created, err := time.Parse(sqliteBackupTimeLayout, stamp)

	return created, err == nil
}

func (m *Maintenance) refreshBackupStorage() time.Time {
	summary, newest, _, err := m.snapshotInventory()
	if err != nil {
		summary = model.BackupStorage{}
	}

	m.mu.Lock()
	m.inventory = summary
	m.mu.Unlock()

	return newest
}

func (m *Maintenance) liveDatabaseInfo() (os.FileInfo, error) {
	if m.databasePath == "" || m.databasePath == ":memory:" {
		return nil, nil
	}

	return os.Stat(m.databasePath)
}

// VACUUM INTO creates its final filename before the data is complete. Only
// count a nonempty snapshot after Backup seals it and SQLite closes its journal.
func (m *Maintenance) completeSnapshot(info os.FileInfo, archive bool) bool {
	if !info.Mode().IsRegular() {
		return false
	}

	if archive {
		return true
	}

	if info.Size() == 0 || info.Mode().Perm() != 0o600 {
		return false
	}

	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		path := filepath.Join(m.backupDir, info.Name()+suffix)
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}

	return true
}

func (m *Maintenance) snapshotInventory() (model.BackupStorage, time.Time, []string, error) {
	keep := m.backupKeep
	if m.backupCompress {
		keep = backupRawMinimum
	}

	summary := model.BackupStorage{KeepRaw: keep, CompressionEnabled: m.backupCompress}

	var newest time.Time

	names := []string{}

	live, err := m.liveDatabaseInfo()
	if err != nil {
		return summary, newest, names, fmt.Errorf("checking sqlite database: %w", err)
	}

	entries, err := os.ReadDir(m.backupDir)
	if err != nil {
		return summary, newest, names, fmt.Errorf("listing sqlite backups: %w", err)
	}

	for _, entry := range entries {
		raw, archive := strings.CutSuffix(entry.Name(), backupArchiveSuffix)

		stamp, ok := backupTime(raw)
		if !ok || !entry.Type().IsRegular() {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			return summary, newest, names, fmt.Errorf("reading sqlite backup metadata: %w", err)
		}

		if !m.completeSnapshot(info, archive) || (live != nil && os.SameFile(live, info)) {
			continue
		}

		if stamp.After(summary.LatestAt) {
			summary.LatestAt = stamp
		}

		if archive {
			summary.ArchiveCount++
			summary.ArchiveBytes += info.Size()

			continue
		}

		names = append(names, raw)
		summary.RawBytes += info.Size()
		newest = stamp // os.ReadDir sorts the fixed-width UTC names.
	}

	summary.RawCount = len(names)
	summary.Available = true
	summary.OverRetention = min(summary.ArchiveCount, max(0, summary.RawCount+summary.ArchiveCount-m.backupKeep))

	return summary, newest, names[:max(0, len(names)-keep)], nil
}

// retainBackups shares a nonblocking directory lock with external archivers.
// An opted-in sweep archives at most one eligible copy. It never expires archives.
func (m *Maintenance) retainBackups(ctx context.Context, now time.Time) (err error) {
	root, err := os.OpenRoot(m.backupDir)
	if err != nil {
		return fmt.Errorf("opening backup root: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()

	dir, err := root.Open(".")
	if err != nil {
		return fmt.Errorf("opening backup directory: %w", err)
	}
	defer func() { err = errors.Join(err, dir.Close()) }()

	if err = unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("locking sqlite backup directory: %w", err)
	}

	_, _, expired, err := m.snapshotInventory()
	if err != nil {
		return err
	}

	if m.backupCompress {
		job := backupArchiver{maintenance: m, root: root, dir: dir, cutoff: now.Add(-backupArchiveDelay)}

		archiveCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()

		return job.run(archiveCtx, expired)
	}

	for _, name := range expired {
		if err := root.Remove(name); err != nil {
			return fmt.Errorf("removing expired sqlite backup %q: %w", name, err)
		}
	}

	return nil
}
