package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const (
	defaultSQLiteBackupInterval = 24 * time.Hour
	defaultSQLiteBackupKeep     = 14
	maxBackupGrace              = 45 * time.Minute
	sqliteBackupTimeLayout      = "20060102T150405Z"
)

// MaintenanceRunner is the bounded store surface used by the scheduler.
type MaintenanceRunner interface {
	Run(context.Context, model.MaintenancePolicy) (model.MaintenanceResult, error)
}

// SQLiteBackupper writes a consistent SQLite snapshot.
type SQLiteBackupper interface {
	Backup(context.Context, string) error
}

// MaintenanceClock makes scheduling and stale-state tests deterministic.
type MaintenanceClock interface {
	Now() time.Time
	After(time.Duration) <-chan time.Time
}

type realMaintenanceClock struct{}

func (realMaintenanceClock) Now() time.Time { return time.Now().UTC() }
func (realMaintenanceClock) After(duration time.Duration) <-chan time.Time {
	return time.After(duration)
}

// MaintenanceConfig wires bounded retention, checkpoint, and backup work.
type MaintenanceConfig struct {
	Store          MaintenanceRunner
	Backupper      SQLiteBackupper
	Policy         model.MaintenancePolicy
	Interval       time.Duration
	BackupInterval time.Duration
	BackupDir      string
	BackupKeep     int
	BackupCompress bool
	DatabasePath   string
	Clock          MaintenanceClock
	Logger         *slog.Logger
}

// Maintenance schedules bounded SQLite housekeeping without blocking boot.
type Maintenance struct {
	store          MaintenanceRunner
	backupper      SQLiteBackupper
	policy         model.MaintenancePolicy
	interval       time.Duration
	backupInterval time.Duration
	backupDir      string
	backupKeep     int
	backupCompress bool
	databasePath   string
	inventory      model.BackupStorage
	clock          MaintenanceClock
	logger         *slog.Logger

	mu                sync.RWMutex
	status            model.MaintenanceStatus
	lastBackupAt      time.Time
	activeBackup      string
	backupCompletedAt time.Time
}

// NewMaintenance builds the SQLite maintenance scheduler.
func NewMaintenance(cfg MaintenanceConfig) *Maintenance {
	interval := cfg.Interval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	backupInterval := cfg.BackupInterval
	if backupInterval <= 0 {
		backupInterval = defaultSQLiteBackupInterval
	}
	clock := cfg.Clock
	if clock == nil {
		clock = realMaintenanceClock{}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	backupKeep := cfg.BackupKeep
	if backupKeep <= 0 {
		backupKeep = defaultSQLiteBackupKeep
	}

	m := &Maintenance{
		store: cfg.Store, backupper: cfg.Backupper, policy: cfg.Policy,
		interval: interval, backupInterval: backupInterval,
		backupDir: cfg.BackupDir, backupKeep: backupKeep, clock: clock, logger: logger,
		backupCompress: cfg.BackupCompress, databasePath: cfg.DatabasePath,
	}
	m.lastBackupAt = m.refreshBackupStorage()

	return m
}

// Run performs an immediate pass and repeats until cancellation. A failed pass
// is recorded and retried; it never terminates the loop.
func (m *Maintenance) Run(ctx context.Context) {
	for ctx.Err() == nil {
		// Catch up once after a long snapshot without allowing a tight loop.
		if m.runOnce(ctx) && ctx.Err() == nil {
			m.runOnce(ctx)
		}

		select {
		case <-ctx.Done():
			return
		case <-m.clock.After(m.interval):
		}
	}
}

// runOnce reports whether a successful snapshot delayed the next sweep.
func (m *Maintenance) runOnce(ctx context.Context) bool {
	defer m.refreshBackupStorage()

	now := m.clock.Now().UTC()
	policy := m.policy
	policy.Now = now

	m.mu.Lock()
	m.status.LastRunAt = now
	m.mu.Unlock()

	result, err := m.store.Run(ctx, policy)
	completed := m.clock.Now().UTC()
	durationMS := completed.Sub(now).Milliseconds()

	m.mu.Lock()
	if err != nil {
		m.status.LastError = err.Error()
		m.mu.Unlock()
		m.logger.Warn("sqlite maintenance failed", "error", err, "duration_ms", durationMS)

		return false
	}

	m.status.LastSuccessAt = completed
	m.status.LastError = ""
	m.status.LastResult = result
	// A successful sweep used to log nothing, so retention was unfalsifiable from
	// the outside: on a GRID host the trim could not run for sixteen days (every
	// write failed on SQLITE_BUSY) and the only visible symptom was a database
	// growing past its window. One line per sweep makes "did retention run, and
	// what did it delete" answerable from the journal.
	m.logger.Info("sqlite maintenance swept",
		"duration_ms", durationMS,
		"class_bytes", result.ClassBytes,
		"over_budget_classes", result.OverBudgetClasses,
		"deleted_rows", result.DeletedRows,
		"deleted_by_table", result.DeletedByTable,
		"database_bytes", result.DatabaseBytes,
		"max_bytes", result.MaxBytes,
		"over_budget", result.OverBudget,
		"wal_checkpointed_frames", result.WALCheckpointedFrames,
	)
	backupDue := m.lastBackupAt.IsZero() || now.Sub(m.lastBackupAt) >= m.backupInterval

	var destination string
	if backupDue {
		destination = filepath.Join(m.backupDir, "touchgrass-"+now.Format(sqliteBackupTimeLayout)+".db")
		m.activeBackup = destination
	}
	m.mu.Unlock()

	if backupDue {
		err := m.Backup(ctx, destination)

		m.mu.Lock()
		m.activeBackup = ""

		if err != nil {
			m.status.LastError = err.Error()
			m.mu.Unlock()
			m.logger.Warn("sqlite backup failed", "error", err)

			return false
		}

		// Retention may fail independently. Mark the snapshot complete so
		// a full disk or busy archive never triggers a new backup every sweep.
		m.lastBackupAt = now
		m.backupCompletedAt = m.clock.Now().UTC()
		m.mu.Unlock()
	}

	if backupDue || m.backupCompress {
		if err := m.retainBackups(ctx, now); err != nil {
			m.mu.Lock()
			m.status.LastError = err.Error()
			m.mu.Unlock()
			m.logger.Warn("sqlite backup retention failed", "error", err)

			return false
		}
	}

	if result.OverBudget {
		m.logger.Warn("sqlite storage budget exceeded", "bytes", result.DatabaseBytes, "max_bytes", result.MaxBytes)
	}

	return backupDue && m.clock.Now().Sub(completed) >= m.interval
}

// Backup validates destination confinement before writing a snapshot.
func (m *Maintenance) Backup(ctx context.Context, destination string) error {
	if m.backupper == nil {
		return errors.New("backing up sqlite: backupper is not configured")
	}
	if err := os.MkdirAll(m.backupDir, 0o700); err != nil {
		return fmt.Errorf("creating sqlite backup directory: %w", err)
	}

	base, err := filepath.Abs(filepath.Clean(m.backupDir))
	if err != nil {
		return fmt.Errorf("resolving sqlite backup directory: %w", err)
	}
	destination, err = filepath.Abs(filepath.Clean(destination))
	if err != nil {
		return fmt.Errorf("resolving sqlite backup destination: %w", err)
	}
	if filepath.Dir(destination) != base {
		return errors.New("backing up sqlite: destination must be directly inside the configured backup directory")
	}

	return m.backupper.Backup(ctx, destination)
}

// Status returns freshness without hiding the last successful result.
func (m *Maintenance) Status() model.MaintenanceStatus {
	m.mu.RLock()
	status := m.status
	activeBackup, backupCompletedAt := m.activeBackup, m.backupCompletedAt
	m.mu.RUnlock()

	// Give an on-time sweep its own bounded window. Beginning a late retry
	// cannot clear a stale result or an error before a successful completion.
	freshSince := status.LastSuccessAt
	if backupCompletedAt.After(freshSince) && status.LastError == "" {
		freshSince = backupCompletedAt
	}

	isRunning := status.LastRunAt.After(freshSince) && status.LastError == ""

	isOnTime := freshSince.IsZero() || status.LastRunAt.Sub(freshSince) <= 2*m.interval
	if isRunning && isOnTime {
		freshSince = status.LastRunAt
	}

	now := m.clock.Now()
	status.Stale = freshSince.IsZero() || now.Sub(freshSince) > 2*m.interval

	// VACUUM INTO can outlast a sweep window. Only recent writes to this
	// scheduled snapshot earn extra time, and never beyond the hard limit.
	if status.Stale && activeBackup != "" && now.Sub(status.LastSuccessAt) <= maxBackupGrace {
		info, err := os.Lstat(activeBackup)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			age := m.clock.Now().Sub(info.ModTime())
			status.Stale = age < 0 || age > 2*m.interval
		}
	}

	return status
}
