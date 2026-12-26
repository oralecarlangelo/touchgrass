package model

import "time"

// ResourceSample describes one generation. Missing counters are unknown.
type ResourceSample struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	ServiceID  string    `json:"service_id"`
	Generation string    `json:"generation"`
	At         time.Time `json:"at"`
	CPU        *float64  `json:"cpu"`
	Memory     *uint64   `json:"memory"`
	AnonGrowth *int64    `json:"anon_growth"`
	Anon       *uint64   `json:"anon"`
	Cache      *uint64   `json:"cache"`
	Limit      *uint64   `json:"limit"`
	OOM        *uint64   `json:"oom"`
	WriteBPS   *float64  `json:"write_bps"`
}

// ResourceProcess is a bounded process observation without arguments.
type ResourceProcess struct {
	PID      int      `json:"pid"`
	Name     string   `json:"name"`
	CPU      *float64 `json:"cpu"`
	RSS      *uint64  `json:"rss"`
	WriteBPS *float64 `json:"write_bps"`
}

// ProfileStack holds root-first symbol names and their sample count.
type ProfileStack struct {
	Frames []string `json:"frames"`
	Count  int      `json:"count"`
}
