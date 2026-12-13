package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestClusterSnapshotCompatibility(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if ReadClusterReport("", now) != nil {
		t.Fatal("legacy mode must omit Kubernetes")
	}

	path := filepath.Join(t.TempDir(), "cluster.json")
	if !ReadClusterReport(path, now).Stale {
		t.Fatal("missing cluster data must be stale")
	}

	data := `{"version":1,"cluster":"east","namespace":"catalog","at":"2026-01-01T00:00:00Z","deployments":[{"name":"shop","uid":"sample","ready":2,"desired":3,"scaling":{"target":60}}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	r := ReadClusterReport(path, now)
	if r.Stale || len(r.Deployments) != 1 || r.Deployments[0].Scaling.CPU != nil {
		t.Fatal("expected live cluster data without a made-up CPU value")
	}

	if !ReadClusterReport(path, now.Add(91*time.Second)).Stale {
		t.Fatal("stale cluster presented as current")
	}
}

func TestPodOwnershipAndEventValidation(t *testing.T) {
	t.Parallel()

	now := time.Now()

	pod := PodStatus{Name: "shop-123", UID: "uid-1", Phase: "Running", Containers: []PodContainer{{Name: "server", LogStatus: "sampled", Events: []PodEvent{{At: now, Event: checkReady}}}}}
	if !validPods([]PodStatus{pod}, map[string]bool{}, now) {
		t.Fatal("expected valid event")
	}

	if validPods([]PodStatus{pod, pod}, map[string]bool{}, now) {
		t.Fatal("accepted duplicate pod UID")
	}

	pod.Containers[0].Events[0].Event = "arbitrary message"
	if validPods([]PodStatus{pod}, map[string]bool{}, now) {
		t.Fatal("accepted raw message")
	}
}

func TestComponentHistory(t *testing.T) {
	t.Parallel()

	now := time.Now()
	m := &Machines{hosts: []Machine{{Name: "east"}}}

	for i := range 32 {
		at := now.Add(time.Duration(i) * time.Second)
		row := MachineStatus{Machine: m.hosts[0], ObservedAt: &at, State: machineActive}
		m.remember(row)
		m.remember(row)
	}

	history := m.Snapshot(now)[0].History
	if len(history) != 30 || !history[0].At.Equal(now.Add(2*time.Second)) {
		t.Fatal("bad sample window")
	}

	check := ComponentCheck{Name: "orders", State: checkReady, Kind: checkPostgres}
	if len(validChecks([]ComponentCheck{check})) != 1 || validChecks([]ComponentCheck{check, check}) != nil {
		t.Fatal("invalid component validation")
	}
}
