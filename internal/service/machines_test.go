package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMachineReports(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	path := filepath.Join(dir, "hosts.json")

	write("hosts.json", `[{"name":"east","role":"Orders"},{"name":"west","role":"Catalog"}]`)
	write("east.json", `{"at":"2026-01-01T00:00:00Z","state":"active","name":"west","console":"https://invalid.example"}`)

	m, err := OpenMachines(path, dir)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	rows := m.Snapshot(now)
	if rows[0].Name != "east" || rows[0].Console != "" || rows[0].State != machineActive || rows[1].State != machineUnknown {
		t.Fatalf("unexpected snapshot: %+v", rows)
	}

	if m.Snapshot(now.Add(2 * time.Minute))[0].State != machineStale {
		t.Fatal("old report remained active")
	}

	for _, bad := range []string{`[{"name":"../private"}]`, `[{"name":"east"},{"name":"east"}]`, `[{"name":"east","console":"javascript:void(0)"}]`} {
		write("hosts.json", bad)

		if _, err := OpenMachines(path, dir); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestMachineServiceHealth(t *testing.T) {
	t.Parallel()

	const (
		owner   = "orders"
		okProbe = "ready"
		bad     = "unhealthy"
	)

	dir := t.TempDir()
	m := &Machines{hosts: []Machine{{Name: "east", ServiceID: owner}}, directory: dir}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	target := "machine://east/ready"
	for _, tc := range []struct {
		state, probe, id, target, want string
		age                            time.Duration
	}{
		{machineActive, okProbe, owner, target, "healthy", 0},
		{machineActive, checkFailed, owner, target, bad, 0},
		{"inactive", okProbe, owner, target, bad, 0},
		{machineActive, "", owner, target, machineUnknown, 0},
		{machineActive, "", owner, "machine://east/state", "healthy", 0},
		{machineActive, okProbe, "inventory-foreign", target, machineUnknown, 0},
		{machineActive, okProbe, owner, target, machineUnknown, 91 * time.Second},
	} {
		data := `{"at":"2026-01-01T00:00:00Z","state":"` + tc.state + `","probe":"` + tc.probe + `"}`
		if err := os.WriteFile(filepath.Join(dir, "east.json"), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}

		got, _ := m.health(tc.id, tc.target, now.Add(tc.age))
		if string(got) != tc.want {
			t.Errorf("%+v got %s", tc, got)
		}
	}
}

func TestIndependentMachineChecks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := &Machines{hosts: []Machine{{Name: "west", Services: map[string]string{testOnboardProject: "site", "admin": "office"}}}, directory: dir}

	data := `{"at":"2026-01-01T00:00:00Z","state":"inactive","checks":[{"name":"site","kind":"http","state":"ready"},{"name":"office","kind":"http","state":"failed"}]}`
	if err := os.WriteFile(filepath.Join(dir, "west.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		id, name, want string
		age            time.Duration
	}{
		{testOnboardProject, "site", "healthy", 0}, {"admin", "office", "unhealthy", 0}, {testOnboardProject, "office", machineUnknown, 0}, {testOnboardProject, "site", machineUnknown, 91 * time.Second},
	} {
		got, _ := m.health(tc.id, "machine://west/checks/"+tc.name, now.Add(tc.age))
		if string(got) != tc.want {
			t.Errorf("%+v got %s", tc, got)
		}
	}
}
