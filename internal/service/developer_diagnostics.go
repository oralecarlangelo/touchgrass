package service

import (
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// Never expose raw deployment, container or database records to the bridge.
// Absent measurements are distinct from observed zero values.
type diagnosticBucket struct {
	At            time.Time `json:"at"`
	Samples       int       `json:"samples,omitempty"`
	PeakCPU       *float64  `json:"peak_cpu_percent,omitempty"`
	PeakMemory    *uint64   `json:"peak_memory_bytes,omitempty"`
	Requests      *int64    `json:"http_requests,omitempty"`
	Errors        int64     `json:"http_errors,omitempty"`
	Connections   *float64  `json:"postgres_connections,omitempty"`
	Evictions     *float64  `json:"redis_evictions,omitempty"`
	Deploys       int       `json:"deployments,omitempty"`
	FailedDeploys int       `json:"failed_deployments,omitempty"`
	Lines         *int64    `json:"log_lines,omitempty"`
	LogErrors     int64     `json:"log_errors,omitempty"`
	Dropped       int64     `json:"log_drops,omitempty"`
}

type diagnosticReport struct {
	Service       string               `json:"service"`
	Environment   string               `json:"environment"`
	Start         time.Time            `json:"start"`
	End           time.Time            `json:"end"`
	BucketMinutes int                  `json:"bucket_minutes"`
	Buckets       []diagnosticBucket   `json:"buckets"`
	LatestSample  *time.Time           `json:"latest_sample,omitempty"`
	PeakCPUAt     *time.Time           `json:"peak_cpu_at,omitempty"`
	PeakCPU       *float64             `json:"peak_cpu_percent,omitempty"`
	HTTP          *PerformanceSnapshot `json:"http,omitempty"`
	PreviousHTTP  *PerformanceSnapshot `json:"previous_http,omitempty"`
	Anomalies     []PerformanceAnomaly `json:"http_anomalies,omitempty"`
	Capped        []string             `json:"capped_sources,omitempty"`
	LogAccess     bool                 `json:"container_log_access"`
	Workload      *WorkloadReport      `json:"workload,omitempty"`
}

func (d *Developer) diagnose(ctx context.Context, c *toolCall) (any, error) {
	in := c.input
	if !c.grant.Diagnostics || in.Service == "" || !validDiagnosticInput(in) {
		return nil, errDeveloper
	}

	window, err := logWindow(in)
	if err != nil {
		return nil, errDeveloper
	}

	c.event.After = window.From.Format(time.RFC3339Nano)
	c.event.Before = window.Until.Format(time.RFC3339Nano)
	q := model.PerformanceRange{ServiceID: in.Service, Start: window.From, End: window.Until, Limit: 10000}
	r := diagnosticReport{
		Service: in.Service, Environment: c.grant.Environment, Start: q.Start, End: q.End,
		BucketMinutes: 1 + int((q.End.Sub(q.Start)-1)/time.Hour),
		Buckets:       []diagnosticBucket{}, LogAccess: c.grant.Logs && c.manifest[in.Service].Containers,
	}

	for at := q.Start.Truncate(time.Minute); at.Before(q.End); at = at.Add(time.Duration(r.BucketMinutes) * time.Minute) {
		r.Buckets = append(r.Buckets, diagnosticBucket{At: at})
	}

	if err := r.resources(ctx, d.db, q); err != nil {
		return nil, err
	}

	signals := store.NewPerformanceStore(d.db)
	if err := r.httpSignals(ctx, signals, q); err != nil {
		return nil, err
	}

	if err := r.databases(ctx, signals, q); err != nil {
		return nil, err
	}

	if r.LogAccess {
		if err := r.logs(ctx, signals, q); err != nil {
			return nil, err
		}

		workload, err := ReadWorkload(ctx, d.db, in.Service, q.Start, q.End)
		if err != nil {
			return nil, err
		}

		r.Workload = &workload
	}

	c.event.Count = len(r.Buckets)

	return r, nil
}

func validDiagnosticInput(in ToolInput) bool {
	return reflect.DeepEqual(in, ToolInput{Service: in.Service, After: in.After, Before: in.Before})
}

func (r *diagnosticReport) bucket(at time.Time) *diagnosticBucket {
	return &r.Buckets[int(at.Sub(r.Buckets[0].At)/time.Minute)/r.BucketMinutes]
}

func (r *diagnosticReport) checkCap(source string, count, limit int) {
	if count == limit {
		r.Capped = append(r.Capped, source)
	}
}

func (r *diagnosticReport) resources(ctx context.Context, db *store.DB, q model.PerformanceRange) error {
	// Historical sample and deployment timestamps have variable precision.
	// Read the boundary seconds too and enforce exact instants after parsing.
	q.Start = q.Start.Add(-time.Second)
	q.End = q.End.Add(time.Second)

	rows, err := store.NewMetricStore(db).ListRange(ctx, q)
	if err != nil {
		return err
	}

	r.checkCap("metrics", len(rows), q.Limit)

	for _, row := range rows {
		if row.SampledAt.Before(r.Start) || !row.SampledAt.Before(r.End) {
			continue
		}

		r.observe(row)
	}

	q.Limit = 1000

	deploys, err := store.NewDeployStore(db).ListRange(ctx, q)
	if err != nil {
		return err
	}

	r.checkCap("deployments", len(deploys), q.Limit)

	for _, row := range deploys {
		if row.CreatedAt.Before(r.Start) || !row.CreatedAt.Before(r.End) {
			continue
		}

		m := r.bucket(row.CreatedAt)
		m.Deploys++

		if row.Outcome == "failure" {
			m.FailedDeploys++
		}
	}

	return nil
}

func (r *diagnosticReport) observe(row model.Metric) {
	m := r.bucket(row.SampledAt)
	m.Samples++

	if m.PeakCPU == nil || *m.PeakCPU < row.CPUPercent {
		m.PeakCPU = &row.CPUPercent
	}

	if m.PeakMemory == nil || *m.PeakMemory < row.MemBytes {
		m.PeakMemory = &row.MemBytes
	}

	if r.PeakCPU == nil || *r.PeakCPU < row.CPUPercent {
		r.PeakCPU, r.PeakCPUAt = &row.CPUPercent, &row.SampledAt
	}

	if r.LatestSample == nil || r.LatestSample.Before(row.SampledAt) {
		r.LatestSample = &row.SampledAt
	}
}

func (r *diagnosticReport) httpSignals(ctx context.Context, s *store.PerformanceStore, q model.PerformanceRange) error {
	rows, err := s.ListHTTP(ctx, q)
	if err != nil {
		return err
	}

	r.checkCap("http", len(rows), q.Limit)

	excluded := func(b model.HTTPMetricBucket) bool { return b.Environment != r.Environment }
	rows = slices.DeleteFunc(rows, excluded)

	if len(rows) == 0 {
		return nil
	}

	current := summarizeHTTP(rows)
	r.HTTP = &current

	for _, row := range rows {
		m := r.bucket(row.BucketStart)
		if m.Requests == nil {
			m.Requests = new(int64)
		}

		*m.Requests += row.RequestCount
		m.Errors += row.ErrorCount
	}

	q.Start, q.End = q.Start.Add(-q.End.Sub(q.Start)), q.Start

	before, err := s.ListHTTP(ctx, q)
	if err != nil {
		return err
	}

	r.checkCap("previous_http", len(before), q.Limit)
	before = slices.DeleteFunc(before, excluded)

	if len(before) > 0 && !slices.Contains(r.Capped, "http") && !slices.Contains(r.Capped, "previous_http") {
		previous := summarizeHTTP(before)
		r.PreviousHTTP = &previous
		r.Anomalies = rankAnomalies(current, previous)
	}

	return nil
}

func (r *diagnosticReport) databases(ctx context.Context, s *store.PerformanceStore, q model.PerformanceRange) error {
	pg, err := s.ListPostgres(ctx, q)
	if err != nil {
		return err
	}

	r.checkCap("postgres", len(pg), q.Limit)

	for _, row := range pg {
		if row.Environment == r.Environment && row.Metric == "connections_total" {
			m := r.bucket(row.BucketStart)
			if m.Connections == nil || *m.Connections < row.Value {
				m.Connections = &row.Value
			}
		}
	}

	redis, err := s.ListRedis(ctx, q)
	if err != nil {
		return err
	}

	r.checkCap("redis", len(redis), q.Limit)

	for _, row := range redis {
		if row.Environment == r.Environment && row.Metric == "evicted_keys" && !row.Reset {
			m := r.bucket(row.BucketStart)
			if m.Evictions == nil {
				m.Evictions = new(float64)
			}

			*m.Evictions += row.Delta
		}
	}

	return nil
}

func (r *diagnosticReport) logs(ctx context.Context, s *store.PerformanceStore, q model.PerformanceRange) error {
	rows, err := s.ListLogVolume(ctx, q)
	if err != nil {
		return err
	}

	r.checkCap("logs", len(rows), q.Limit)

	for _, row := range rows {
		if row.Environment != r.Environment {
			continue
		}

		m := r.bucket(row.BucketStart)
		if m.Lines == nil {
			m.Lines = new(int64)
		}

		*m.Lines += row.LineCount
		m.Dropped += row.DroppedCount

		if row.Severity == model.LogLevelError {
			m.LogErrors += row.LineCount
		}
	}

	return nil
}
