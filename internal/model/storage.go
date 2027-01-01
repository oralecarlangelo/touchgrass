package model

import "time"

// StorageEntry is one Docker object. Unknown sizes remain null.
type StorageEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	SizeBytes *int64 `json:"size_bytes"`
	Status    string `json:"status"`
	Project   string `json:"project,omitempty"`
}

// ApplicationStorage attributes only measured writable layers and volumes to
// their Compose project. Bind mounts and shared image layers are excluded.
type ApplicationStorage struct {
	Name          string `json:"name"`
	Containers    int    `json:"containers"`
	Volumes       int    `json:"volumes"`
	WritableBytes int64  `json:"writable_bytes"`
	VolumeBytes   int64  `json:"volume_bytes"`
	UnknownSizes  int    `json:"unknown_sizes"`
}

// CleanupPreview estimates eligible objects without authorizing any changes.
// Cache records can overlap other objects, so totals must remain separate.
type CleanupPreview struct {
	ProtectedImages  int   `json:"protected_images"`
	DanglingImages   int   `json:"dangling_images"`
	DanglingBytes    int64 `json:"dangling_bytes"`
	CacheBytes       int64 `json:"cache_bytes"`
	CacheBudgetBytes int64 `json:"cache_budget_bytes"`
	CacheReviewBytes int64 `json:"cache_review_bytes"`
	CacheReviewCount int   `json:"cache_review_count"`
	UnknownSizes     int   `json:"unknown_sizes"`
}

// StorageUsage reports Docker accounting without summing overlapping layers.
type StorageUsage struct {
	Applications     []ApplicationStorage `json:"applications"`
	Cleanup          *CleanupPreview      `json:"cleanup,omitempty"`
	Capacity         *CapacityForecast    `json:"capacity,omitempty"`
	Backups          *BackupStorage       `json:"backups,omitempty"`
	Admission        *DeployAdmission     `json:"admission,omitempty"`
	SampledAt        time.Time            `json:"sampled_at"`
	ImageLayersBytes *int64               `json:"image_layers_bytes"`
	Entries          []StorageEntry       `json:"entries"`
	Freshness        CollectionFreshness  `json:"freshness"`
	// Missing names parts (images, containers, volumes, build_cache) not
	// measured in the last collection; their values may be carried over.
	Missing []string `json:"missing"`
}
