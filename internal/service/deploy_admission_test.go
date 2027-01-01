package service

import (
	"errors"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func testReadyHost() model.SystemSnapshot {
	total, used := int64(200<<30), int64(120<<30)
	ram, busy, cpu := int64(8<<30), int64(3<<30), 32.0
	now := time.Now()

	return model.SystemSnapshot{
		DiskTotalBytes: &total, DiskUsedBytes: &used, MemUsedBytes: &busy, MemTotalBytes: &ram, CPUPercent: &cpu,
		HostFreshness: model.CollectionFreshness{ObservedAt: &now, Complete: true},
	}
}

func TestDeploymentPressure(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		set  func(*model.SystemSnapshot)
		want string
	}{
		{"ready", func(*model.SystemSnapshot) {}, ""},
		{"at floor", func(s *model.SystemSnapshot) { *s.DiskUsedBytes = 180 << 30 }, ""},
		{"below floor", func(s *model.SystemSnapshot) { *s.DiskUsedBytes = 180<<30 + 1 }, "disk"},
		{"stale", func(s *model.SystemSnapshot) { s.HostFreshness.Stale = true }, capacityUnknown},
		{"future heartbeat", func(s *model.SystemSnapshot) { *s.HostFreshness.ObservedAt = time.Now().Add(time.Hour) }, capacityUnknown},
		{"missing", func(s *model.SystemSnapshot) { s.DiskTotalBytes = nil }, capacityUnknown},
		{"invalid disk", func(s *model.SystemSnapshot) { *s.DiskUsedBytes = 210 << 30 }, capacityUnknown},
		{"ram", func(s *model.SystemSnapshot) { *s.MemUsedBytes = 8 << 30 }, "memory"},
		{resourceCPU, func(s *model.SystemSnapshot) { *s.CPUPercent = 99 }, resourceCPU},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			host := testReadyHost()
			tc.set(&host)

			if got := deploymentPressure(host); got != tc.want {
				t.Fatalf("pressure: got %q want %q", got, tc.want)
			}
		})
	}
}

func TestDeploymentAdmission(t *testing.T) {
	t.Parallel()

	host := testReadyHost()

	c := NewCutover(CutoverConfig{DeployGuard: true, HostSnapshot: func(bool) model.SystemSnapshot { return host }})
	if err := c.claimRun("api"); err != nil {
		t.Fatal(err)
	}

	if got := c.Admission(); got.Status != "busy" || got.Reason != "active" || !got.Enforced {
		t.Fatal(got)
	}

	if err := c.claimRun("web"); !errors.Is(err, ErrConflict) {
		t.Fatalf("parallel deploy: %v", err)
	}

	c.releaseRun("api")

	*host.DiskUsedBytes = 196 << 30

	if err := c.claimRun("web"); !errors.Is(err, ErrConflict) {
		t.Fatalf("low disk: %v", err)
	}

	if err := c.claimOperation("web", true); err != nil {
		t.Fatalf("emergency rollback: %v", err)
	}

	if err := c.claimOperation("web", true); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate rollback: %v", err)
	}

	c.releaseRun("web")

	observer := NewCutover(CutoverConfig{HostSnapshot: func(bool) model.SystemSnapshot { return host }})
	if got := observer.Admission(); got.Status != capacityBlocked || got.Enforced {
		t.Fatal(got)
	}

	if err := observer.claimRun("web"); err != nil {
		t.Fatal(err)
	}
}

func TestDeploymentRechecksBeforeReservation(t *testing.T) {
	t.Parallel()

	controller := NewCutover(CutoverConfig{DeployGuard: true, HostSnapshot: func(fresh bool) model.SystemSnapshot {
		host := testReadyHost()
		if fresh {
			*host.DiskUsedBytes = 194 << 30
		}

		return host
	}})

	if view := controller.Admission(); view.Status != "ready" {
		t.Fatal(view)
	}

	if err := controller.claimRun("worker"); !errors.Is(err, ErrConflict) || controller.Active("worker") {
		t.Fatalf("expected fresh disk check to reject the run without reserving it: %v", err)
	}
}

func TestConcurrentDeployReservation(t *testing.T) {
	t.Parallel()

	controller := NewCutover(CutoverConfig{DeployGuard: true, HostSnapshot: func(bool) model.SystemSnapshot {
		return testReadyHost()
	}})
	start := make(chan struct{})
	results := make(chan error, 2)

	for _, id := range []string{"worker-a", "worker-b"} {
		go func() {
			<-start

			results <- controller.claimRun(id)
		}()
	}

	close(start)

	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}

	if first != nil || !errors.Is(second, ErrConflict) {
		t.Fatalf("expected one admission and one conflict, got %v and %v", first, second)
	}
}
