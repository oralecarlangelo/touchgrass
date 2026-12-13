package service

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// Machine maps one operator-defined host to an optional log stream and console.
type Machine struct {
	Services  map[string]string `json:"services,omitempty"`
	Name      string            `json:"name"`
	Role      string            `json:"role"`
	ServiceID string            `json:"service_id,omitempty"`
	Console   string            `json:"console,omitempty"`
}

// MachineMetrics keeps measurements optional for first-generation reporters.
type MachineMetrics struct {
	Checks   []ComponentCheck `json:"checks,omitempty"`
	CPU      *float64         `json:"cpu_percent,omitempty"`
	Memory   *float64         `json:"memory_percent,omitempty"`
	Disk     *float64         `json:"disk_percent,omitempty"`
	Uptime   *uint64          `json:"uptime_secs,omitempty"`
	Restarts *uint64          `json:"restarts,omitempty"`
	Probe    string           `json:"probe,omitempty"`
}

func machinePercent(v *float64) *float64 {
	if v == nil || *v < 0 || *v > 100 {
		return nil
	}

	return v
}

// MachineStatus includes only current reports from the trusted host adapter.
type MachineStatus struct {
	History []HostSample `json:"history,omitempty"`
	Machine
	MachineMetrics
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	State      string     `json:"state"`
	Release    string     `json:"release,omitempty"`
}

// Machines holds the fixed inventory and the adapter's report directory.
type Machines struct {
	mu        sync.RWMutex
	history   map[string][]HostSample
	hosts     []Machine
	directory string
}

var machineName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// OpenMachines loads trusted configuration once. Browser requests cannot select files or origins.
func OpenMachines(path, directory string) (*Machines, error) {
	if path == "" {
		return nil, nil
	}

	body, err := os.ReadFile(path) //nolint:gosec // Fixed operator configuration at process startup.
	if err != nil {
		return nil, fmt.Errorf("reading machine inventory: %w", err)
	}

	m := &Machines{directory: directory}
	if err := json.Unmarshal(body, &m.hosts); err != nil {
		return nil, fmt.Errorf("parsing machine inventory: %w", err)
	}

	if err := m.validateInventory(); err != nil {
		return nil, err
	}

	return m, nil
}

func (m *Machines) validateInventory() error {
	seen := map[string]bool{}
	for _, host := range m.hosts {
		if !machineName.MatchString(host.Name) || seen[host.Name] {
			return fmt.Errorf("%w: invalid or duplicate machine", ErrInvalidInput)
		}

		seen[host.Name] = true
		for id, check := range host.Services {
			if !serviceIDPattern.MatchString(id) || !machineName.MatchString(check) || host.ServiceID == id {
				return fmt.Errorf("%w: invalid machine service mapping", ErrInvalidInput)
			}
		}

		if host.Console != "" {
			u, err := url.Parse(host.Console)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
				return fmt.Errorf("%w: invalid machine console", ErrInvalidInput)
			}
		}
	}

	return nil
}

// Snapshot never treats a missed report as evidence of a powered-off VM.
func (m *Machines) Snapshot(now time.Time) []MachineStatus {
	if m == nil {
		return []MachineStatus{}
	}

	rows := make([]MachineStatus, 0, len(m.hosts))
	for _, host := range m.hosts {
		row := m.status(host, now)
		m.mu.RLock()
		row.History = slices.Clone(m.history[host.Name])
		m.mu.RUnlock()

		rows = append(rows, row)
	}

	return rows
}

func (m *Machines) status(host Machine, now time.Time) MachineStatus {
	row := MachineStatus{Machine: host, State: machineUnknown}
	if m.directory == "" {
		return row
	}

	data, err := os.ReadFile(filepath.Join(m.directory, host.Name+".json"))
	if err != nil {
		return row
	}

	var report struct {
		MachineMetrics
		At      time.Time `json:"at"`
		State   string    `json:"state"`
		Release string    `json:"release"`
	}

	if json.Unmarshal(data, &report) != nil || report.At.IsZero() || report.At.After(now.Add(10*time.Second)) {
		return row
	}

	row.ObservedAt = &report.At
	if now.Sub(report.At) > 90*time.Second {
		row.State = machineStale

		return row
	}

	row.MachineMetrics = report.MachineMetrics
	row.Checks = validChecks(row.Checks)
	row.CPU = machinePercent(row.CPU)
	row.Memory = machinePercent(row.Memory)
	row.Disk = machinePercent(row.Disk)

	if row.Probe != checkReady && row.Probe != checkFailed {
		row.Probe = ""
	}

	switch report.State {
	case machineActive, checkFailed, "inactive", "activating", "deactivating", "reloading":
		row.State = report.State
	}

	if machineName.MatchString(report.Release) {
		row.Release = report.Release
	}

	return row
}

// WithMachines enables opt-in service observations from the fixed inventory.
func (in *Inventory) WithMachines(m *Machines) *Inventory {
	in.machines = m
	return in
}

// Only the mapped service can consume a report. A state-only check must be explicit.
func (m *Machines) health(id, target string, now time.Time) (model.Health, *model.HealthProbeView) {
	detail := &model.HealthProbeView{CheckedAt: now, Source: "machine", Failure: "report_unavailable"}
	if m == nil || id == "" {
		return model.HealthUnknown, detail
	}

	for _, host := range m.hosts {
		prefix := "machine://" + host.Name
		if name, ok := host.Services[id]; ok && target == prefix+"/checks/"+name {
			row := m.status(host, now)
			return row.componentHealth(name, detail)
		}

		if host.ServiceID == id && (target == prefix+"/ready" || target == prefix+"/state") {
			return m.status(host, now).health(target == prefix+"/state", detail)
		}
	}

	return model.HealthUnknown, detail
}

// Independent checks on a shared host must never inherit a sibling's probe.
func (row MachineStatus) componentHealth(name string, detail *model.HealthProbeView) (model.Health, *model.HealthProbeView) {
	if row.ObservedAt != nil {
		detail.CheckedAt = *row.ObservedAt
	}

	for _, check := range row.Checks {
		if check.Name != name {
			continue
		}

		if check.Kind == "systemd" {
			detail.Source = "process"
		}

		switch check.State {
		case checkReady:
			detail.Failure = ""
			return model.HealthHealthy, detail
		case checkFailed:
			detail.Failure = "readiness_failed"
			return model.HealthUnhealthy, detail
		}
	}

	return model.HealthUnknown, detail
}

func (row MachineStatus) health(stateOnly bool, detail *model.HealthProbeView) (model.Health, *model.HealthProbeView) {
	if row.ObservedAt != nil {
		detail.CheckedAt = *row.ObservedAt
	}

	switch {
	case row.State == machineStale || row.State == machineUnknown:
		return model.HealthUnknown, detail
	case row.State != machineActive:
		detail.Failure = "service_inactive"
		return model.HealthUnhealthy, detail
	case stateOnly:
		detail.Source = "process"
	case row.Probe == checkFailed:
		detail.Failure = "readiness_failed"
		return model.HealthUnhealthy, detail
	case row.Probe != checkReady:
		return model.HealthUnknown, detail
	}

	detail.Failure = ""

	return model.HealthHealthy, detail
}

const (
	checkFailed    = "failed"
	checkRedis     = "redis"
	checkPostgres  = "postgres"
	machineUnknown = "unknown"
	machineStale   = "stale"
	machineActive  = "active"
	checkReady     = "ready"
)

// ComponentCheck distinguishes reachability, protocol checks and process state.
type ComponentCheck struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	State string `json:"state"`
}

func validChecks(checks []ComponentCheck) []ComponentCheck {
	if len(checks) > 32 {
		return nil
	}

	seen := map[string]bool{}
	for _, c := range checks {
		if seen[c.Name] || !machineName.MatchString(c.Name) {
			return nil
		}

		seen[c.Name] = true
		switch c.Kind {
		case "http", "tcp", "systemd", "docker", "websocket", checkPostgres, checkRedis:
		default:
			return nil
		}

		switch c.State {
		case checkReady, checkFailed, machineUnknown:
		default:
			return nil
		}
	}

	return checks
}

// HostSample is a host reading, never a claim about one process.
type HostSample struct {
	At     time.Time `json:"at"`
	CPU    *float64  `json:"cpu_percent,omitempty"`
	Memory *float64  `json:"memory_percent,omitempty"`
	Disk   *float64  `json:"disk_percent,omitempty"`
	State  string    `json:"state"`
}

func (m *Machines) sample(now time.Time) {
	if m == nil {
		return
	}

	for _, host := range m.hosts {
		row := m.status(host, now)
		if row.ObservedAt == nil || row.State == machineStale {
			continue
		}

		m.remember(row)
	}
}

func (m *Machines) remember(row MachineStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.history == nil {
		m.history = make(map[string][]HostSample)
	}

	samples := m.history[row.Name]
	if n := len(samples); n > 0 && !row.ObservedAt.After(samples[n-1].At) {
		return
	}

	const capacity = 30
	if len(samples) >= capacity {
		samples = samples[1:]
	}

	m.history[row.Name] = append(samples, HostSample{At: *row.ObservedAt, CPU: row.CPU, Memory: row.Memory, Disk: row.Disk, State: row.State})
}
