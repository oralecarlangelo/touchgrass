package service

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// No daemon calls. Stop on ambiguity, on managed deployments, or on a recent
// container lifecycle change (including external blue/green rollouts).
func (d *Diagnostics) safe(ctx context.Context) bool {
	summary, err := d.cfg.Inventory.Summary(ctx)
	if err != nil || !summary.Complete || summary.Stale {
		return false
	}

	services, err := store.NewServiceStore(d.cfg.DB).All(ctx)
	if err != nil || d.cfg.Busy("") {
		return false
	}

	for _, svc := range services {
		if d.cfg.Busy(svc.ID) {
			return false
		}
	}

	now := time.Now().UTC()
	recent := model.PerformanceRange{Start: now.Add(-2 * time.Minute), End: now, Limit: 1}

	deployments, err := store.NewDeployStore(d.cfg.DB).ListRange(ctx, recent)
	if err != nil || len(deployments) > 0 {
		return false
	}

	source := store.NewPerformanceStore(d.cfg.DB)

	events, err := source.ListContainerEvents(ctx, recent)
	if err != nil || len(events) > 0 {
		return false
	}

	return d.routeSafe(ctx, source, now)
}

func (d *Diagnostics) routeSafe(ctx context.Context, source *store.PerformanceStore, now time.Time) bool {
	route := d.cfg.Settings.ProtectedRoute
	if route == "" {
		return true
	}

	cursor, err := source.Get(ctx, "nginx")

	age := now.Sub(cursor.LastSuccessAt)
	if err != nil || !cursor.CoverageComplete || age < 0 || age > 3*time.Minute || d.cfg.ServiceID == "" {
		return false
	}

	end := cursor.LastSuccessAt.Truncate(time.Minute)

	const limit = 2000

	buckets, err := source.ListHTTP(ctx, model.PerformanceRange{
		ServiceID: d.cfg.ServiceID,
		Start:     end.Add(-5 * time.Minute), End: end.Add(time.Minute), Limit: limit,
	})

	return err == nil && len(buckets) < limit && healthyRoute(buckets, route, end)
}

func healthyRoute(buckets []model.HTTPMetricBucket, route string, end time.Time) bool {
	var requests, slow int64

	for _, b := range buckets {
		if b.RouteFamily != route || b.Method == http.MethodOptions {
			continue
		}

		if b.ErrorCount > 0 || b.Histogram.Counts[9] > 0 {
			return false
		}

		if b.BucketStart.Before(end) {
			requests += b.RequestCount
			slow += b.Histogram.Counts[8]
		} else if b.Histogram.Counts[8] >= 2 {
			return false
		}
	}

	return requests > 0 && (slow < 2 || slow*20 <= requests)
}

func readProfileCPU() (cpuSample, bool) {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuSample{}, false
	}

	sample, err := parseCPUStat(string(raw))

	return sample, err == nil
}

func (d *Diagnostics) pressureOK(prev *cpuSample) bool {
	sample, ok := d.cpu()
	percent, valid := cpuUsage(prev, sample)
	*prev = sample

	return ok && valid && percent < 80
}
