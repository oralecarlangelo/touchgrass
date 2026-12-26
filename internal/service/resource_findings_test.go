package service

import (
	"strings"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

type signalTest struct {
	name                                  string
	grow, burst, write, cpu, gap, restart bool
	want                                  string
}

func (tc signalTest) history(s model.ResourceSample) []model.ResourceSample {
	history := []model.ResourceSample{}

	for i := range 65 {
		row := s
		row.At = s.At.Add(-time.Duration(i) * time.Minute)
		cpu, writes := 0.0, 0.0
		cache := uint64(100-i) << 24

		anon := uint64(i%10+1) << 20
		if tc.grow {
			anon = cache
		}

		if tc.cpu {
			cpu = 25
		}

		if (tc.burst && i == 0) || (tc.write && i < 5) {
			writes = 20 << 20
		}

		if tc.restart && i > 0 {
			row.Generation = "0"
		}

		if tc.gap && i%2 == 1 {
			continue
		}

		row.CPU, row.WriteBPS, row.Anon, row.Cache = &cpu, &writes, &anon, &cache
		history = append(history, row)
	}

	return history
}

func TestResourceSignals(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC().Truncate(time.Minute)

	cases := []signalTest{
		{name: "growing memory", grow: true, want: "memory"},
		{name: "cache and sawtooth"},
		{name: "backup spike", burst: true},
		{name: "sustained writes idle baseline", write: true, want: "writes"},
		{name: "cpu threshold", cpu: true, want: resourceCPU},
		{name: "missing samples", cpu: true, gap: true},
		{name: "replaced container", cpu: true, restart: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s := model.ResourceSample{ID: "worker", At: now, Generation: "1"}

			var got strings.Builder

			for _, f := range resourceDecisions(s, tc.history(s)) {
				if f.Breach {
					got.WriteString(f.Signal)
				}
			}

			if got.String() != tc.want {
				t.Fatalf("breaches=%q, want %q", got.String(), tc.want)
			}
		})
	}
}

func TestResourceInbox(t *testing.T) {
	t.Parallel()
	db := openInventoryDB(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Minute)
	cpu := 50.0

	samples := []model.ResourceSample{}
	for i := range 5 {
		samples = append(samples, model.ResourceSample{ID: "host:docker", Name: "docker", At: now.Add(-time.Duration(i) * time.Minute), Generation: "gen", CPU: &cpu})
	}

	if err := db.SaveResources(ctx, samples); err != nil {
		t.Fatal(err)
	}

	inbox := store.NewNotificationStore(db)
	if err := EvaluateResources(ctx, db, samples[:1], false); err != nil {
		t.Fatal(err)
	}

	if n, err := inbox.CountUnread(ctx, ""); err != nil || n != 0 {
		t.Fatalf("silent mode %v %v", n, err)
	}

	for i := range 7 {
		sample := samples[0]

		sample.At = now.Add(time.Duration(i) * time.Minute)
		if i >= 2 {
			cpu = 0
		}

		if err := db.SaveResources(ctx, []model.ResourceSample{sample}); err != nil {
			t.Fatal(err)
		}

		if err := EvaluateResources(ctx, db, []model.ResourceSample{sample}, true); err != nil {
			t.Fatal(err)
		}
	}

	verifyResourceInbox(t, inbox)
}

func verifyResourceInbox(t *testing.T, inbox *store.NotificationStore) {
	t.Helper()

	ctx := t.Context()
	if notes, err := inbox.ListForServices(ctx, []string{testServiceAPI}, 10); err != nil || len(notes) != 0 {
		t.Fatalf("host alert leakage: %v %v", notes, err)
	}

	notes, err := inbox.List(ctx, "", 10)
	if err != nil || len(notes) != 2 || !strings.HasPrefix(notes[0].Title, "Recovered") || notes[1].Kind != "resource" {
		t.Fatalf("notifications %v %v", notes, err)
	}
}
