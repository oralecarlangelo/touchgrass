//go:build integration

package service

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

func TestSQLiteArchiveRestore(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	db := openInventoryDB(t)
	ctx := t.Context()

	marker, err := store.NewNotificationStore(db).Insert(ctx, "", model.NotificationAlertBreach, "Restore drill", "Snapshot marker")
	if err != nil {
		t.Fatal(err)
	}

	for day := 1; day <= 4; day++ {
		name := fmt.Sprintf("touchgrass-202401%02dT000000Z.db", day)
		if err := db.Backup(ctx, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}

	first := filepath.Join(dir, "touchgrass-20240101T000000Z.db")

	original, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}

	maintenance := NewMaintenance(MaintenanceConfig{BackupDir: dir, BackupCompress: true})
	if err := maintenance.retainBackups(ctx, time.Now().Add(4*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	contents := verifyBackupContents(t, first, original)
	target := filepath.Join(t.TempDir(), "restored.db")

	if err := os.WriteFile(target, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	restored, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := restored.Close(); err != nil {
			t.Error(err)
		}
	})

	rows, err := store.NewNotificationStore(restored).List(ctx, "", 1)
	if err != nil || len(rows) != 1 || rows[0].ID != marker.ID || rows[0].Body != marker.Body {
		t.Fatalf("missing restored marker: %v, %v", rows, err)
	}
}
