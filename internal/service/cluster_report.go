package service

import (
	"encoding/json"
	"io"
	"os"
	"time"
)

// ClusterReport is a sanitized namespace snapshot. It never contains Kubernetes credentials.
type ClusterReport struct {
	Paused      bool               `json:"paused,omitempty"`
	Version     int                `json:"version"`
	Cluster     string             `json:"cluster"`
	Namespace   string             `json:"namespace"`
	At          time.Time          `json:"at"`
	Stale       bool               `json:"stale"`
	Deployments []DeploymentStatus `json:"deployments"`
}

// DeploymentStatus keeps HPA measurements separate from deployment readiness.
type DeploymentStatus struct {
	Pods      *[]PodStatus   `json:"pods,omitempty"`
	Name      string         `json:"name"`
	UID       string         `json:"uid"`
	Desired   uint32         `json:"desired"`
	Current   uint32         `json:"current"`
	Ready     uint32         `json:"ready"`
	Available uint32         `json:"available"`
	Updated   uint32         `json:"updated"`
	Scaling   *ScalingStatus `json:"scaling,omitempty"`
}

// ScalingStatus describes the autoscaler's recommendation, never a command.
type ScalingStatus struct {
	Minimum     uint32  `json:"minimum"`
	Maximum     uint32  `json:"maximum"`
	Recommended *uint32 `json:"recommended"`
	CPU         *uint32 `json:"cpu"`
	Target      *uint32 `json:"target"`
	Limited     bool    `json:"limited"`
}

// ReadClusterReport reads an operator-selected local file. Absent configuration
// leaves legacy installations unchanged. Failed reads return a stale snapshot.
func ReadClusterReport(path string, now time.Time) *ClusterReport {
	if path == "" {
		return nil
	}

	unavailable := &ClusterReport{Stale: true, Deployments: []DeploymentStatus{}}

	f, err := os.Open(path) //nolint:gosec // Fixed by the server operator at startup.
	if err != nil {
		return unavailable
	}

	const limit = 256 * 1024

	data, readErr := io.ReadAll(io.LimitReader(f, limit+1))
	if err := f.Close(); err != nil || readErr != nil || len(data) > limit {
		return unavailable
	}

	var report ClusterReport
	if json.Unmarshal(data, &report) != nil || !report.valid(now) {
		return unavailable
	}

	report.Stale = !report.Paused && now.Sub(report.At) > 90*time.Second

	return &report
}

func (r ClusterReport) valid(now time.Time) bool {
	if r.Version != 1 || r.At.IsZero() || r.At.After(now.Add(10*time.Second)) {
		return false
	}

	if !machineName.MatchString(r.Cluster) || !machineName.MatchString(r.Namespace) || r.Deployments == nil {
		return false
	}

	if r.Paused && len(r.Deployments) > 0 {
		return false
	}

	return r.validDeployments(now)
}

func (r ClusterReport) validDeployments(now time.Time) bool {
	seen := map[string]bool{}
	for _, d := range r.Deployments {
		if !machineName.MatchString(d.Name) || !machineName.MatchString(d.UID) || seen[d.UID] {
			return false
		}

		seen[d.UID] = true
		if d.Pods != nil && !validPods(*d.Pods, seen, now) {
			return false
		}
	}

	return true
}

// PodStatus belongs to a deployment through its controller UID chain.
type PodStatus struct {
	Name       string         `json:"name"`
	UID        string         `json:"uid"`
	Phase      string         `json:"phase"`
	Ready      bool           `json:"ready"`
	Containers []PodContainer `json:"containers"`
}

// PodContainer describes one regular container in a pod.
type PodContainer struct {
	Name      string     `json:"name"`
	Ready     bool       `json:"ready"`
	Restarts  uint32     `json:"restarts"`
	LogStatus string     `json:"log_status,omitempty"`
	Events    []PodEvent `json:"events,omitempty"`
}

// PodEvent carries a fixed category without raw log text.
type PodEvent struct {
	At    time.Time `json:"at"`
	Event string    `json:"event"`
}

func validPods(pods []PodStatus, seen map[string]bool, now time.Time) bool {
	for _, pod := range pods {
		if !machineName.MatchString(pod.Name) || !machineName.MatchString(pod.UID) || seen[pod.UID] || len(pod.Containers) == 0 {
			return false
		}

		seen[pod.UID] = true
		switch pod.Phase {
		case "Running", "Pending", "Succeeded", "Failed", "Unknown", "Terminating":
		default:
			return false
		}

		names := map[string]bool{}
		for _, c := range pod.Containers {
			if names[c.Name] || !validContainer(c, now) {
				return false
			}

			names[c.Name] = true
		}
	}

	return true
}

func validContainer(c PodContainer, now time.Time) bool {
	if !machineName.MatchString(c.Name) || len(c.Events) > 5 {
		return false
	}

	switch c.LogStatus {
	case "", "deferred", "unavailable":
		return len(c.Events) == 0
	case "sampled":
	default:
		return false
	}

	for _, event := range c.Events {
		if event.At.IsZero() || event.At.After(now.Add(10*time.Second)) {
			return false
		}

		switch event.Event {
		case "starting", checkReady, "warning", "error", "fatal":
		default:
			return false
		}
	}

	return true
}
