package model

import "time"

// CapacityPoint is the latest available-space observation for one UTC hour.
type CapacityPoint struct {
	SampledAt time.Time `json:"sampled_at"`
	FreeBytes int64     `json:"free_bytes"`
}

// CapacityForecast describes the host filesystem, independently of Docker
// accounting. A positive growth rate means disk space is being consumed.
type CapacityForecast struct {
	Status            string          `json:"status"`
	Stale             bool            `json:"stale"`
	SampledAt         *time.Time      `json:"sampled_at"`
	TotalBytes        *int64          `json:"total_bytes"`
	FreeBytes         *int64          `json:"free_bytes"`
	FloorBytes        *int64          `json:"floor_bytes"`
	WarningBytes      *int64          `json:"warning_bytes"`
	GrowthBytesPerDay *float64        `json:"growth_bytes_per_day"`
	HoursToFloor      *float64        `json:"hours_to_floor"`
	History           []CapacityPoint `json:"history"`
}
