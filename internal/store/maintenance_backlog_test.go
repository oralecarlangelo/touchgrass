package store

import (
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestLogBudgetAcrossSources(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		excess    int64
		want      int64
		stillOver bool
	}{
		{name: "one byte over", excess: 1, want: 1},
		{name: "bounded catch up", excess: 500, want: 4},
		{name: "more work left", excess: 700, want: 4, stillOver: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openTestDB(t)

			now := time.Date(2026, 5, 6, 2, 30, 0, 0, time.UTC)
			for i := range 7 {
				_, err := db.sql.ExecContext(ctx, `INSERT INTO log_lines(service_id,container,stream,line,ts)
					VALUES (?, 'worker','stdout',printf('%0100d',?),?)`,
					testServiceAPI, i, formatFixedTime(now.Add(time.Duration(i)*time.Second)),
				)
				if err != nil {
					t.Fatal(err)
				}
			}

			_, err := db.sql.ExecContext(ctx, `INSERT INTO sdk_logs(service_id,ts,level,severity,message)
				VALUES (?,?,'info',9,'recent')`, testServiceAPI, formatFixedTime(now.Add(time.Minute)))
			if err != nil {
				t.Fatal(err)
			}

			s := NewMaintenanceStore(db)
			policy := model.MaintenancePolicy{Now: now, BatchSize: 2, CatchUpBatches: 2}

			before, err := s.Run(ctx, policy)
			if err != nil {
				t.Fatal(err)
			}

			policy.LogMaxBytes = before.ClassBytes["logs"] - tc.excess

			after, err := s.Run(ctx, policy)
			if err != nil {
				t.Fatal(err)
			}

			keptRecent := after.DeletedByTable["sdk_logs"] == 0
			if after.DeletedRows != tc.want || !keptRecent || after.ClassBytes["logs"] >= before.ClassBytes["logs"] {
				t.Fatalf("wrong log trim: %+v", after)
			}

			if after.OverBudget != tc.stillOver {
				t.Fatalf("budget not refreshed: %+v", after)
			}
		})
	}
}

func TestRoutineEventBacklog(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := t.Context()
	now := time.Date(2026, 5, 6, 2, 30, 0, 0, time.UTC)

	old := formatFixedTime(now.Add(-25 * time.Hour))

	events := []string{"start", "exec_create", "exec_start", "exec_die", "exec_detach", "exec_start", "exec_die"}
	for i, event := range events {
		stamp := old
		if i == len(events)-1 {
			stamp = formatFixedTime(now)
		}

		_, err := db.sql.ExecContext(ctx, `INSERT INTO container_events
			(source_event_id,occurred_at,service_id,environment,event_type,container_name,compose_service,expected,created_at)
			VALUES (?,?,'','prod',?,'worker','',0,?)`, i, stamp, event, stamp)
		if err != nil {
			t.Fatal(err)
		}
	}

	s := NewMaintenanceStore(db)

	policy := model.MaintenancePolicy{
		Now: now, BatchSize: 2, CatchUpBatches: 2, PerformanceMaxBytes: 1,
		RetentionContainerEvents: 30 * 24 * time.Hour,
	}

	for _, want := range []int64{4, 1, 0} {
		r, err := s.Run(ctx, policy)
		if err != nil {
			t.Fatal(err)
		}

		if !r.OverBudget || r.ClassBytes["performance"] < 2*128 || r.ClassBytes["security"] < 2*192 {
			t.Fatalf("missing shared event pressure: %+v", r)
		}

		if r.DeletedRows != want {
			t.Fatalf("deleted %d, want %d", r.DeletedRows, want)
		}
	}

	var protected int

	err := db.sql.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM container_events WHERE event_type='start' OR occurred_at=?",
		formatFixedTime(now),
	).Scan(&protected)
	if err != nil || protected != 2 {
		t.Fatalf("retained %d protected rows: %v", protected, err)
	}
}
