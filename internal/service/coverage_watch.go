package service

import (
	"context"
	"errors"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// Only the diagnostics loop owns this state. Never turn an unavailable
// database read into a recovery. A quiet but successful log poll is healthy.
type gapState struct {
	since time.Time
	fired bool
}

func (d *Diagnostics) checkCoverage(ctx context.Context, instances []model.ContainerInstance, now time.Time) {
	defs, err := store.NewServiceStore(d.cfg.DB).All(ctx)
	if err != nil {
		return
	}

	logs := store.NewCursorStore(d.cfg.DB)
	metrics := store.NewMetricStore(d.cfg.DB)

	for _, def := range defs {
		if def.Strategy == model.StrategyRecreate {
			cfg, decodeErr := decodeRecreate(def)
			if decodeErr != nil || machineTarget(cfg) {
				continue
			}
		}

		samples, readErr := metrics.ListByService(ctx, def.ID, time.Time{}, 1)
		if readErr == nil {
			var at time.Time
			if len(samples) > 0 {
				at = samples[0].SampledAt
			}

			d.reportGap(ctx, def.ID, "container metrics", now, at, d.cfg.MetricInterval)
		}

		oldest, ok := lastLogSuccess(ctx, logs, instances, def.ID)
		if ok {
			d.reportGap(ctx, def.ID, "log collection", now, oldest, d.cfg.LogInterval)
		}
	}
}

func lastLogSuccess(ctx context.Context, logs *store.CursorStore, instances []model.ContainerInstance, id string) (time.Time, bool) {
	var oldest time.Time

	found, valid := false, true

	for _, inst := range instances {
		if inst.ServiceID != id {
			continue
		}

		cursor, readErr := logs.Get(ctx, logCursorSource(inst.ID))
		if readErr != nil && !errors.Is(readErr, store.ErrCollectorCursorNotFound) {
			valid = false
			break
		}

		if !found || cursor.LastSuccessAt.Before(oldest) {
			oldest = cursor.LastSuccessAt
		}

		found = true
	}

	return oldest, valid && found
}

func (d *Diagnostics) reportGap(ctx context.Context, id, source string, now, at time.Time, interval time.Duration) {
	key := id + "/" + source
	state := d.coverage[key]
	delay := max(3*interval, 2*time.Minute)

	stale := at.IsZero() || at.After(now) || now.Sub(at) > delay
	if stale && state.since.IsZero() {
		state.since = now
		d.coverage[key] = state

		return
	}

	if stale == state.fired || (stale && now.Sub(state.since) < time.Minute) {
		if !stale {
			delete(d.coverage, key)
		}

		return
	}

	title, body := "Restored "+source, "Fresh observations are available again."
	if stale {
		title, body = "Missing "+source, "Check collector health and container ownership. The service has no recent successful observation."
	}

	if _, err := store.NewNotificationStore(d.cfg.DB).Insert(ctx, id, "resource", title, body); err != nil {
		d.cfg.Logger.Warn("failed to record collector state", "service", id)
		return
	}

	if stale {
		state.fired = true
		d.coverage[key] = state
	} else {
		delete(d.coverage, key)
	}
}
