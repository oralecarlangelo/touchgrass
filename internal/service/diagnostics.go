package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/config"
	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/procstats"
	"github.com/oralecarlangelo/touchgrass/internal/profiler"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// DiagnosticsConfig supplies local sources. The inventory is already reconciled by the fleet loop.
type DiagnosticsConfig struct {
	Settings       config.Diagnostics
	MetricInterval time.Duration
	LogInterval    time.Duration
	DB             *store.DB
	Inventory      *FleetInventory
	Audit          *Audit
	ServiceID      string
	Busy           func(string) bool
	Logger         *slog.Logger
}

// Diagnostics collects local resource counters independently from Docker.
type Diagnostics struct {
	cfg      DiagnosticsConfig
	sampler  *procstats.Sampler
	cpu      func() (cpuSample, bool)
	leader   func(string) (string, error)
	gen      func(string) (string, error)
	ready    func(context.Context, string) error
	capture  func(context.Context, string, string) ([]model.ProfileStack, error)
	jobs     chan *captureJob
	mu       sync.Mutex
	history  []*captureJob
	coverage map[string]gapState
}

// NewDiagnostics builds an idle collector without accessing the host.
func NewDiagnostics(cfg DiagnosticsConfig) *Diagnostics {
	return &Diagnostics{
		cfg: cfg, coverage: map[string]gapState{}, cpu: readProfileCPU, leader: procstats.Leader, sampler: procstats.New(), gen: procstats.Generation, ready: profiler.Ready,
		capture: profiler.Capture, jobs: make(chan *captureJob),
	}
}

// Enabled reports whether diagnostics have been explicitly enabled.
func (d *Diagnostics) Enabled() bool { return d != nil && d.cfg.Settings.Enabled }

// Run owns the capture worker and periodic resource collection until shutdown.
func (d *Diagnostics) Run(ctx context.Context) {
	if !d.Enabled() {
		return
	}

	var wg sync.WaitGroup

	wg.Go(func() { d.worker(ctx) })
	defer wg.Wait()

	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	for {
		d.collect(ctx)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (d *Diagnostics) collect(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	instances, err := d.cfg.Inventory.RunningContainers(ctx)
	if err != nil {
		d.cfg.Logger.Warn("resource inventory unavailable", "error", err)
		return
	}

	if d.cfg.Settings.Notify {
		d.checkCoverage(ctx, instances, time.Now().UTC())
	}

	ids := make([]string, 0, len(instances))

	names := make(map[string]model.ContainerInstance, len(instances))
	for _, v := range instances {
		ids = append(ids, v.ID)
		names[v.ID] = v
	}

	samples := d.sampler.Sample(ctx, ids)
	if len(samples) == 0 {
		return
	}

	for i := range samples {
		if v, ok := names[samples[i].ID]; ok {
			samples[i].Name = v.Name
			samples[i].ServiceID = v.ServiceID
		}
	}

	if err := d.cfg.DB.SaveResources(ctx, samples); err != nil {
		d.cfg.Logger.Warn("resource collection failed", "error", err)
		return
	}

	if err := EvaluateResources(ctx, d.cfg.DB, samples, d.cfg.Settings.Notify); err != nil {
		d.cfg.Logger.Warn("resource evaluation failed", "error", err)
	}
}

// Resources returns latest samples for the fleet or time series for a single target.
func (d *Diagnostics) Resources(ctx context.Context, id string, window time.Duration) ([]model.ResourceSample, error) {
	if !d.Enabled() {
		return []model.ResourceSample{}, nil
	}

	samples, err := d.cfg.DB.Resources(ctx, id, time.Now().Add(-window))
	if err != nil {
		return nil, fmt.Errorf("reading diagnostics: %w", err)
	}

	if samples == nil {
		samples = []model.ResourceSample{}
	}

	return samples, nil
}

func (d *Diagnostics) live(ctx context.Context, id, generation string) bool {
	if !d.Enabled() || id == "" || generation == "" {
		return false
	}

	samples, err := d.Resources(ctx, id, 3*time.Minute)
	if err != nil || len(samples) == 0 || samples[len(samples)-1].Generation != generation {
		return false
	}

	current, err := d.gen(id)

	return err == nil && current == generation
}

// Processes verifies identity on both sides of the interval.
func (d *Diagnostics) Processes(ctx context.Context, id, generation string) ([]model.ResourceProcess, bool, error) {
	if !d.live(ctx, id, generation) {
		return nil, false, procstats.ErrUnavailable
	}

	rows, err := d.sampler.Processes(ctx, id)
	if err != nil && !errors.Is(err, procstats.ErrTruncated) {
		return nil, false, fmt.Errorf("process snapshot: %w", err)
	}

	if !d.live(ctx, id, generation) {
		return nil, false, procstats.ErrUnavailable
	}

	return rows, err != nil, nil
}

// Profiles returns newest first. Profile payloads are immutable and memory-only.
func (d *Diagnostics) Profiles(id string) []Profile {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.expire()

	out := []Profile{}

	for _, job := range slices.Backward(d.history) {
		if job.target == id {
			out = append(out, job.result)
		}
	}

	return out
}

func (d *Diagnostics) expire() {
	d.history = slices.DeleteFunc(d.history, func(j *captureJob) bool { return time.Since(j.result.StartedAt) >= time.Hour })
}
