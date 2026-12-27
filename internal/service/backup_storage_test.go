package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"golang.org/x/sys/unix"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func seedSQLiteCopies(t *testing.T, count int) (string, []string, []byte) {
	t.Helper()
	root := t.TempDir()
	data := bytes.Repeat([]byte("SQLite format 3\x00snapshot"), 2000)

	paths := make([]string, count)
	for i := range count {
		paths[i] = filepath.Join(root, fmt.Sprintf("touchgrass-202401%02dT000000Z.db", i+1))
		if err := os.WriteFile(paths[i], data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return root, paths, data
}

func TestBackupStorageIncludesExternalArchives(t *testing.T) {
	t.Parallel()

	dir, files, data := seedSQLiteCopies(t, 5)
	if err := os.Rename(files[0], files[0]+backupArchiveSuffix); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(files[1], filepath.Join(dir, "touchgrass-20240106T000000Z.db.zst")); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "not-a-backup.db.zst"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	m := NewMaintenance(MaintenanceConfig{BackupDir: dir, BackupKeep: 3, DatabasePath: files[1]})
	report := m.BackupStorage()

	expected := model.BackupStorage{
		Available: true, RawCount: 3, ArchiveCount: 1, RawBytes: int64(3 * len(data)), ArchiveBytes: int64(len(data)),
		KeepRaw: 3, LatestAt: time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC), OverRetention: 1,
	}
	if *report != expected {
		t.Fatalf("inventory=%+v", report)
	}

	report.RawCount = 99

	if err := os.Remove(files[2]); err != nil {
		t.Fatal(err)
	}

	if m.BackupStorage().RawCount != 3 {
		t.Fatal("inventory not cached or mutated by caller")
	}

	if err := m.retainBackups(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{files[0] + backupArchiveSuffix, files[1]} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}

	m.refreshBackupStorage()

	if got := m.BackupStorage().RawCount; got != 2 {
		t.Fatalf("raw = %d", got)
	}

	if NewMaintenance(MaintenanceConfig{BackupDir: filepath.Join(dir, "missing")}).BackupStorage().Available {
		t.Fatal("missing directory reported as empty")
	}
}

func TestVerifiedBackupRoundTrip(t *testing.T) {
	t.Parallel()
	dir, files, data := seedSQLiteCopies(t, 5)
	now := time.Now().Add(4 * 24 * time.Hour)

	m := NewMaintenance(MaintenanceConfig{BackupDir: dir, BackupKeep: 1, BackupCompress: true})
	if err := m.retainBackups(t.Context(), now); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(files[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("raw copy still present: %v", err)
	}

	for _, path := range files[1:] {
		assertContents(t, path, data)
	}

	verifyBackupContents(t, files[0], data)

	for range 2 {
		if err := m.retainBackups(t.Context(), now); err != nil {
			t.Fatal(err)
		}
	}

	m.refreshBackupStorage()

	summary := m.BackupStorage()
	if !summary.CompressionEnabled || summary.RawCount != 3 || summary.KeepRaw != 3 || summary.ArchiveCount != 2 {
		t.Fatalf("retention = %+v", summary)
	}

	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 7 {
		t.Fatalf("unexpected leftovers: %d, %v", len(entries), err)
	}
}

func verifyBackupContents(t *testing.T, path string, data []byte) []byte {
	t.Helper()

	archive, err := os.ReadFile(filepath.Clean(path + backupArchiveSuffix))
	if err != nil {
		t.Fatal(err)
	}

	reader, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	restored, err := reader.DecodeAll(archive, nil)
	if err != nil || !bytes.Equal(restored, data) {
		t.Fatalf("round trip: %v", err)
	}

	checksum, err := os.ReadFile(filepath.Clean(path + backupChecksumSuffix))
	if err != nil || string(checksum) != fmt.Sprintf("%x  %s\n", sha256.Sum256(data), filepath.Base(path)) {
		t.Fatalf("checksum mismatch: %v", err)
	}

	return restored
}

func TestBackupArchiveSafety(t *testing.T) {
	t.Parallel()

	for _, scenario := range []string{"open", "wal", "hardlink", "recent", "collision", "checksum", "unsafe"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			dir, files, contents := seedSQLiteCopies(t, 4)
			first := files[0]
			ctx := t.Context()
			now := time.Now().Add(4 * 24 * time.Hour)

			var err error

			switch scenario {
			case "wal":
				err = os.WriteFile(first+"-wal", contents, 0o600)
			case "hardlink":
				err = os.Link(first, first+".extra")
			case "unsafe":
				err = os.Chmod(first, 0o400)
			case "recent":
				now = time.Now()
			case "collision":
				err = os.WriteFile(first+backupArchiveSuffix, contents, 0o600)
			case "checksum":
				err = os.WriteFile(first+backupChecksumSuffix, contents, 0o600)
			case "open":
				lockBackup(t, first)
			}

			if err != nil {
				t.Fatal(err)
			}

			m := NewMaintenance(MaintenanceConfig{BackupDir: dir, BackupCompress: true})
			if err = m.retainBackups(ctx, now); err != nil {
				t.Fatalf("retention err = %v", err)
			}

			assertContents(t, first, contents)

			if scenario == "collision" {
				assertContents(t, first+backupArchiveSuffix, contents)
			}
		})
	}
}

func assertContents(t *testing.T, path string, expected []byte) {
	t.Helper()

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil || !bytes.Equal(data, expected) {
		t.Fatalf("changed backup data: %v", err)
	}
}

func lockBackup(t *testing.T, path string) {
	t.Helper()

	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})

	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
}

func TestBusyBackupDirectoryDoesNotRepeatSnapshot(t *testing.T) {
	t.Parallel()
	dir, _, _ := seedSQLiteCopies(t, 4)
	lockBackup(t, dir)

	backupper := &backupStub{}

	m := NewMaintenance(MaintenanceConfig{
		Store: &maintenanceStoreStub{}, BackupDir: dir,
		BackupCompress: true, Backupper: backupper, Logger: slog.New(slog.DiscardHandler),
	})
	for range 2 {
		m.runOnce(t.Context())

		if m.Status().LastError == "" {
			t.Fatal("expected retention conflict")
		}
	}

	if len(backupper.destinations) != 1 {
		t.Fatalf("backups = %d", len(backupper.destinations))
	}
}

func TestInterruptedBackupArchiveKeepsRaw(t *testing.T) {
	t.Parallel()
	dir, files, data := seedSQLiteCopies(t, 4)
	m := NewMaintenance(MaintenanceConfig{BackupDir: dir, BackupCompress: true})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if !errors.Is(m.retainBackups(ctx, time.Now().Add(4*24*time.Hour)), context.Canceled) {
		t.Fatal("expected cancellation")
	}

	assertContents(t, files[0], data)
}

func TestInterruptedPublicationRetainsRaw(t *testing.T) {
	t.Parallel()

	dir, files, data := seedSQLiteCopies(t, 4)
	m := NewMaintenance(MaintenanceConfig{BackupDir: dir, BackupCompress: true})

	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})

	a := backupArchiver{root: root, maintenance: m}

	name := filepath.Base(files[0])
	if err := os.WriteFile(files[0]+backupChecksumSuffix, data, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "partial"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := a.publish(name, "partial", []byte{}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("collision err: %v", err)
	}

	if err := m.retainBackups(t.Context(), time.Now().Add(4*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	assertContents(t, files[0], data)
	assertContents(t, files[0]+backupChecksumSuffix, data)
	assertContents(t, files[0]+backupArchiveSuffix, data)
}

func TestIncompleteSnapshotDoesNotAdvanceRetentionOrSchedule(t *testing.T) {
	t.Parallel()

	for _, state := range []string{"-journal", "-wal", "-shm", "zero length", "unsealed"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()

			dir, files, _ := seedSQLiteCopies(t, 4)
			pending := files[3]

			var err error

			switch state {
			case "zero length":
				err = os.Truncate(pending, 0)
			case "unsealed":
				err = os.Chmod(pending, 0o400)
			default:
				err = os.WriteFile(pending+state, nil, 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			backupper := &backupStub{}
			now := time.Date(2024, 1, 4, 1, 0, 0, 0, time.UTC)
			m := NewMaintenance(MaintenanceConfig{
				Store: &maintenanceStoreStub{}, Backupper: backupper, BackupDir: dir, BackupCompress: true,
				Clock: &maintenanceClockStub{now: now}, Logger: slog.New(slog.DiscardHandler),
			})

			summary, latest, expired, err := m.snapshotInventory()
			if err != nil {
				t.Fatal(err)
			}

			if summary.RawCount != 3 || latest.Day() != 3 || !summary.LatestAt.Equal(latest) || len(expired) != 0 {
				t.Fatalf("pending snapshot affected inventory: %+v, newest %v, expired %v", summary, latest, expired)
			}

			m.runOnce(t.Context())

			if len(backupper.destinations) != 1 {
				t.Fatal("pending snapshot suppressed a due backup")
			}
		})
	}
}
