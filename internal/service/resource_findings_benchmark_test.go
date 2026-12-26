package service

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// BenchmarkResourcePass includes a local SQLite write plus the decision pass
// with 44 targets and warm baselines. Sampling costs are measured separately.
func BenchmarkResourcePass(b *testing.B) {
	db, err := store.Open(filepath.Join(b.TempDir(), "resources.db"))
	if err != nil {
		b.Fatal(err)
	}

	b.Cleanup(func() {
		if err := db.Close(); err != nil {
			b.Error(err)
		}
	})

	ctx := b.Context()
	if _, err := db.MigrateUp(ctx); err != nil {
		b.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Minute)
	samples := make([]model.ResourceSample, 44)
	cpu, writes := 1.2, 170000.0
	memory := uint64(123456789)

	for i := range samples {
		id := fmt.Sprintf("%064x", i)
		samples[i] = model.ResourceSample{
			ID: id, Generation: id, At: now, CPU: &cpu, WriteBPS: &writes,
			Memory: &memory, Anon: &memory, Cache: &memory, Limit: &memory,
		}
	}

	pass := func() {
		for i := range samples {
			samples[i].At = now
		}

		if err := db.SaveResources(ctx, samples); err != nil {
			b.Fatal(err)
		}

		if err := EvaluateResources(ctx, db, samples, true); err != nil {
			b.Fatal(err)
		}

		now = now.Add(time.Minute)
	}

	for range 65 {
		pass()
	}

	b.ReportAllocs()

	for b.Loop() {
		pass()
	}
}
