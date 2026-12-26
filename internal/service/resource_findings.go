package service

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// EvaluateResources reads the just-saved pass. Dry runs provide replay
// evidence without mutating incident state or notifying operators.
func EvaluateResources(ctx context.Context, db *store.DB, samples []model.ResourceSample, notify bool) error {
	decisions := []store.ResourceDecision{}

	for _, s := range samples {
		if s.Generation == "" {
			continue
		}

		history, err := db.Resources(ctx, s.ID, s.At.Add(-64*time.Minute))
		if err != nil {
			return fmt.Errorf("reading resource history: %w", err)
		}

		decisions = append(decisions, resourceDecisions(s, history)...)
	}

	if notify {
		return store.NewNotificationStore(db).RecordResources(ctx, decisions)
	}

	for _, d := range decisions {
		if d.Breach {
			slog.DebugContext(ctx, "resource dry run", "signal", d.Signal, "target", d.Sample.ID, "detail", d.Detail)
		}
	}

	return nil
}

const (
	resourceMiB = 1 << 20
	resourceCPU = "cpu"
)

func resourceDecisions(s model.ResourceSample, history []model.ResourceSample) []store.ResourceDecision {
	var recent [65]model.ResourceSample

	for _, row := range history {
		if row.ServiceID != s.ServiceID || row.Generation != s.Generation || row.ID != s.ID {
			continue
		}

		i := s.At.Unix()/60 - row.At.Unix()/60
		if i >= 0 && i < int64(len(recent)) {
			recent[i] = row
		}
	}

	out := []store.ResourceDecision{}

	for _, rule := range []func([]model.ResourceSample) store.ResourceDecision{cpuDecision, memoryDecision, writeDecision} {
		if d := rule(recent[:]); d.Signal != "" {
			d.Sample = s
			out = append(out, d)
		}
	}

	return out
}

func cpuDecision(rows []model.ResourceSample) store.ResourceDecision {
	var (
		total float64
		n     int
	)

	for _, row := range rows[:5] {
		if row.CPU != nil {
			total += *row.CPU
			n++
		}
	}

	if n < 4 || rows[0].CPU == nil || rows[4].At.IsZero() {
		return store.ResourceDecision{}
	}

	avg := total / float64(n)

	return store.ResourceDecision{
		Signal: resourceCPU, Title: "CPU hotspot", Breach: avg >= 25,
		Detail: fmt.Sprintf("Five-minute host CPU share %.1f%% (%d/5 samples, threshold 25%%).", avg, n),
	}
}

func memoryDecision(rows []model.ResourceSample) store.ResourceDecision {
	// Require evidence of this generation before the three windows to
	// exclude startup. Ignore file-cache growth and ordinary GC sawteeth.
	if rows[0].Anon == nil || rows[34].At.IsZero() {
		return store.ResourceDecision{}
	}

	var lows [3]uint64
	for i := range lows {
		values := []uint64{}

		for _, row := range rows[i*10 : (i+1)*10] {
			if row.Anon != nil {
				values = append(values, *row.Anon)
			}
		}

		if len(values) < 8 {
			return store.ResourceDecision{}
		}

		lows[i] = slices.Min(values)
	}

	rising := lows[0] > lows[1] && lows[1] > lows[2]
	growth := rising && lows[0]-lows[2] >= 64*resourceMiB && float64(lows[0]) >= float64(lows[2])*1.2

	return store.ResourceDecision{
		Signal: "memory", Title: "Possible memory retention", Breach: growth,
		Detail: fmt.Sprintf("Anonymous memory lows across three 10-minute windows: %d, %d, %d MiB. Check allocation trends.",
			lows[2]/resourceMiB, lows[1]/resourceMiB, lows[0]/resourceMiB),
	}
}

func writeDecision(rows []model.ResourceSample) store.ResourceDecision {
	if rows[0].WriteBPS == nil {
		return store.ResourceDecision{}
	}

	prior := []float64{}

	for _, row := range rows[5:] {
		if row.WriteBPS != nil {
			prior = append(prior, *row.WriteBPS)
		}
	}

	if len(prior) < 45 {
		return store.ResourceDecision{}
	}

	slices.Sort(prior)
	median := (prior[(len(prior)-1)/2] + prior[len(prior)/2]) / 2

	var (
		total        float64
		n, sustained int
	)

	for _, row := range rows[:5] {
		if row.WriteBPS == nil {
			continue
		}

		total += *row.WriteBPS
		n++

		if *row.WriteBPS >= 2*resourceMiB {
			sustained++
		}
	}

	if n < 4 {
		return store.ResourceDecision{}
	}

	avg := total / float64(n)

	return store.ResourceDecision{
		Signal: "writes", Title: "Sustained disk writes", Breach: sustained >= 3 && avg >= 2*resourceMiB && avg >= 3*median,
		Detail: fmt.Sprintf("Five-minute average %.1f MiB/s, prior hour median %.1f MiB/s. About %.1f MiB over %d observed minutes.",
			avg/resourceMiB, median/resourceMiB, total*60/resourceMiB, n),
	}
}
