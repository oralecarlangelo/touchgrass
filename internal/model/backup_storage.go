package model

import "time"

// BackupStorage is the last SQLite snapshot inventory. No paths or hashes leave the host.
type BackupStorage struct {
	Available          bool      `json:"available"`
	RawCount           int       `json:"raw_count"`
	RawBytes           int64     `json:"raw_bytes"`
	ArchiveCount       int       `json:"archive_count"`
	ArchiveBytes       int64     `json:"archive_bytes"`
	KeepRaw            int       `json:"keep_raw"`
	CompressionEnabled bool      `json:"compression_enabled"`
	LatestAt           time.Time `json:"latest_at,omitzero"`
	OverRetention      int       `json:"over_retention"`
}
