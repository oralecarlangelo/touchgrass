package service

import (
	"fmt"
	"math"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// DeploymentHost uses the heartbeat for CPU deltas. Check the filesystem
// again immediately before launch since a build can consume GiBs in seconds.
func (s *System) DeploymentHost(fresh bool) model.SystemSnapshot {
	host := s.CachedSnapshot()
	if fresh {
		host.DiskUsedBytes, host.DiskTotalBytes = hostDisk(s.hostRoot)
	}

	return host
}

func validReading(total, used *int64) bool {
	return total != nil && used != nil && *total > 0 && *used >= 0 && *used <= *total
}

func currentHostSample(f model.CollectionFreshness) bool {
	return !f.Stale && f.ObservedAt != nil && !f.ObservedAt.IsZero() && !f.ObservedAt.After(time.Now())
}

func deploymentPressure(host model.SystemSnapshot) string {
	if !currentHostSample(host.HostFreshness) ||
		!validReading(host.DiskTotalBytes, host.DiskUsedBytes) {
		return capacityUnknown
	}

	if *host.DiskTotalBytes-*host.DiskUsedBytes < DeploymentFloor(*host.DiskTotalBytes) {
		return "disk"
	}

	if !validReading(host.MemTotalBytes, host.MemUsedBytes) {
		return capacityUnknown
	}

	if *host.MemTotalBytes-*host.MemUsedBytes < *host.MemTotalBytes/10 {
		return "memory"
	}

	if host.CPUPercent == nil || math.IsNaN(*host.CPUPercent) || *host.CPUPercent < 0 {
		return capacityUnknown
	}

	if *host.CPUPercent >= 95 {
		return resourceCPU
	}

	return ""
}

func (c *Cutover) pressure(fresh bool) string {
	if c.hostSnapshot == nil {
		return capacityUnknown
	}

	return deploymentPressure(c.hostSnapshot(fresh))
}

// Admission is an estimate. Only claimOperation reserves the controller.
func (c *Cutover) Admission() model.DeployAdmission {
	c.mutex.Lock()
	busy := len(c.runs) > 0
	c.mutex.Unlock()

	result := model.DeployAdmission{Enforced: c.deployGuard, Status: "ready"}
	if busy {
		result.Status, result.Reason = "busy", "active"
		return result
	}

	result.Reason = c.pressure(false)
	switch result.Reason {
	case capacityUnknown:
		result.Status = capacityUnknown
	case "disk", "memory", resourceCPU:
		result.Status = capacityBlocked
	}

	return result
}

func (c *Cutover) claimOperation(serviceID string, rollback bool) error {
	enforce := c.deployGuard && !rollback
	if enforce {
		if reason := c.pressure(true); reason != "" {
			return fmt.Errorf("%w: deployment deferred by host capacity check (%s)", ErrConflict, reason)
		}
	}

	c.mutex.Lock()
	defer c.mutex.Unlock()

	if c.runs[serviceID] {
		return fmt.Errorf("%w: deploy already running for %q", ErrConflict, serviceID)
	}

	if enforce && len(c.runs) > 0 {
		return fmt.Errorf("%w: another deployment is running on this host", ErrConflict)
	}

	c.runs[serviceID] = true

	return nil
}
