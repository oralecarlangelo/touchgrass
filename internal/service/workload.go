package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// WorkloadReport projects only numeric evidence from bounded, service-scoped log reads.
// CPU fields are disjoint process counters. Nested span CPU is never added.
type WorkloadReport struct {
	Lines          int        `json:"lines"`
	Partial        bool       `json:"partial"`
	RuntimeSamples int        `json:"runtimeSamples"`
	ElapsedMS      int64      `json:"elapsedMs"`
	WorkerCPUMS    int64      `json:"workerCpuMs"`
	MaxRSS         int64      `json:"maxRssMiB"`
	MaxLagMS       int64      `json:"maxLagMs"`
	Jobs           int        `json:"jobs"`
	JobCPUMS       int64      `json:"jobCpuMs"`
	JobWallMS      int64      `json:"jobWallMs"`
	JobPeakMiB     int64      `json:"jobPeakMiB"`
	MaxJobCPUMS    int64      `json:"maxJobCpuMs"`
	PeakAt         *time.Time `json:"peakAt,omitempty"`
	QueueSamples   int        `json:"queueSamples"`
	MaxQueueMS     int64      `json:"maxQueueMs"`
	HTTP           int        `json:"http"`
	Errors         int        `json:"errors"`
	Timed          int        `json:"timed"`
	MaxResponseMS  float64    `json:"maxResponseMs"`
}

type workloadRecord struct {
	WorkerCPU *int64   `json:"workerCpuMs"`
	Elapsed   int64    `json:"elapsedMs"`
	RSS       int64    `json:"rssMiB"`
	Lag       int64    `json:"timerLagMs"`
	ChildCPU  *int64   `json:"childCpuMs"`
	Wall      int64    `json:"wallMs"`
	Peak      int64    `json:"childPeakRssMiB"`
	Queue     *int64   `json:"queueWaitMs"`
	Response  *float64 `json:"responseTime"`
	Res       struct {
		Status int `json:"statusCode"`
	} `json:"res"`
}

// ReadWorkload is shared by authorized console and private diagnostics readers.
func ReadWorkload(ctx context.Context, db *store.DB, serviceID string, start, end time.Time) (WorkloadReport, error) {
	return readWindow(ctx, store.NewLogStore(db), serviceID, start, end)
}

// Workload aggregates an authorized service's retained container logs on demand.
func (c *LogCollector) Workload(ctx context.Context, id string, start, end time.Time) (WorkloadReport, error) {
	if _, err := c.services.Get(ctx, id); err != nil {
		return WorkloadReport{}, err
	}

	return readWindow(ctx, c.logs, id, start, end)
}

func readWindow(ctx context.Context, logs *store.LogStore, id string, start, end time.Time) (WorkloadReport, error) {
	var out WorkloadReport
	if id == "" || start.IsZero() || !start.Before(end) || end.Sub(start) > 24*time.Hour {
		return out, fmt.Errorf("%w: workload window", ErrInvalidInput)
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	const limit = 4096

	until := end.Add(-time.Nanosecond)
	filter := store.LogFilter{ServiceID: id, Since: &start, Until: &until, Limit: 256}
	size := 0

	for {
		rows, err := logs.Search(ctx, filter)
		if err != nil {
			return WorkloadReport{}, fmt.Errorf("reading workload: %w", err)
		}

		for _, row := range rows {
			size += len(row.Line)
			if out.Lines >= limit || size > 8<<20 {
				out.Partial = true
				return out, nil
			}

			out.Lines++
			out.observe(row.Line, row.Ts)
			filter.BeforeID = row.ID
		}

		if len(rows) < filter.Limit {
			return out, nil
		}
	}
}

var (
	accessStatus    = regexp.MustCompile(`"(?:GET|POST|PUT|PATCH|DELETE|OPTIONS|HEAD) [^" ]+ HTTP/[0-9.]+" ([1-5][0-9]{2}) `)
	requestDuration = regexp.MustCompile(`(?:slow request|big answer) [A-Z]+ [^ ]+ ([1-5][0-9]{2}) ([0-9]{1,9})ms `)
)

func (w *WorkloadReport) observe(line string, at time.Time) {
	if match := accessStatus.FindStringSubmatch(line); match != nil {
		status, _ := strconv.Atoi(match[1])
		w.request(status, nil)

		return
	}

	if match := requestDuration.FindStringSubmatch(line); match != nil {
		status, _ := strconv.Atoi(match[1])
		duration, _ := strconv.ParseFloat(match[2], 64)
		w.request(status, &duration)

		return
	}

	i := strings.IndexByte(line, '{')
	if i < 0 {
		return
	}

	var r workloadRecord
	if err := json.NewDecoder(strings.NewReader(line[i:])).Decode(&r); err != nil {
		return
	}

	w.request(r.Res.Status, r.Response)
	w.observeCounters(r, at)
}

func validCounter(v *int64) bool { return v != nil && *v >= 0 && *v <= 1_000_000_000 }

func (w *WorkloadReport) observeCounters(r workloadRecord, at time.Time) {
	const ceiling = 1_000_000_000

	if validCounter(r.Queue) {
		w.QueueSamples++
		w.MaxQueueMS = max(w.MaxQueueMS, *r.Queue)
	}

	if validCounter(r.WorkerCPU) && r.Elapsed > 0 && r.Elapsed <= ceiling {
		w.RuntimeSamples++
		w.WorkerCPUMS += *r.WorkerCPU
		w.ElapsedMS += r.Elapsed
		w.MaxRSS = max(w.MaxRSS, r.RSS)
		w.MaxLagMS = max(w.MaxLagMS, r.Lag)
	}

	if !validCounter(r.ChildCPU) || r.Wall <= 0 || r.Wall > ceiling {
		return
	}

	w.Jobs++
	w.JobCPUMS += *r.ChildCPU
	w.JobWallMS += r.Wall

	w.JobPeakMiB = max(w.JobPeakMiB, r.Peak)
	if *r.ChildCPU > w.MaxJobCPUMS {
		w.MaxJobCPUMS = *r.ChildCPU
		w.PeakAt = &at
	}
}

func (w *WorkloadReport) request(status int, duration *float64) {
	if status < 100 || status > 599 {
		return
	}

	w.HTTP++
	if status >= 500 {
		w.Errors++
	}

	if duration != nil && *duration >= 0 && *duration < 1e9 {
		w.Timed++
		w.MaxResponseMS = max(w.MaxResponseMS, *duration)
	}
}
