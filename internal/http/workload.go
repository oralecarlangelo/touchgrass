package http

import (
	nethttp "net/http"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/service"
)

func (s *Server) handleWorkload(w nethttp.ResponseWriter, r *nethttp.Request) {
	q := r.URL.Query()
	start, errStart := parseLogBound(q.Get("after"))

	end, errEnd := parseLogBound(q.Get("before"))
	if end == nil {
		now := time.Now().UTC()
		end = &now
	}

	if start == nil {
		at := end.Add(-time.Hour)
		start = &at
	}

	if errStart != nil || errEnd != nil || !end.After(*start) || end.Sub(*start) > 24*time.Hour {
		writeError(w, s.logger, service.ErrInvalidInput, "expected an increasing RFC3339 window of at most 24 hours", "invalid_request", nethttp.StatusBadRequest)
		return
	}

	report, err := s.logs.Workload(r.Context(), r.PathValue("id"), *start, *end)
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to read workload")
		return
	}

	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, s.logger, nethttp.StatusOK, report)
}
