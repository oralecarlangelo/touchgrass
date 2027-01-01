package http

import (
	nethttp "net/http"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

type backupReporter interface {
	BackupStorage() *model.BackupStorage
}

func (s *Server) handleStorageUsage(w nethttp.ResponseWriter, r *nethttp.Request) {
	usage, err := s.system.StorageUsage(r.Context())
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to inspect docker storage")
		return
	}

	if s.sampler != nil {
		forecast := s.sampler.CapacityForecast()
		usage.Capacity = &forecast
	}

	if reporter, ok := s.maintenance.(backupReporter); ok {
		usage.Backups = reporter.BackupStorage()
	}

	if s.cutover != nil {
		admission := s.cutover.Admission()
		usage.Admission = &admission
	}

	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, s.logger, nethttp.StatusOK, usage)
}
