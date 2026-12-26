package http

import (
	"errors"
	nethttp "net/http"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/authz"
	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/procstats"
	"github.com/oralecarlangelo/touchgrass/internal/service"
)

func (s *Server) handleDiagnostics(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "private, no-store")

	rows, err := s.diagnostics.Resources(r.Context(), "", 5*time.Minute)
	if err != nil {
		writeServiceError(w, s.logger, err, "Failed to read resource samples.")
		return
	}

	writeJSON(w, s.logger, nethttp.StatusOK, map[string]any{"enabled": s.diagnostics.Enabled(), "samples": rows})
}

func (s *Server) handleDiagnosticTarget(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "private, no-store")

	id := r.PathValue("id")

	window := 24 * time.Hour
	if r.URL.Query().Get("hours") == "168" {
		window *= 7
	}

	rows, err := s.diagnostics.Resources(r.Context(), id, window)
	if err != nil {
		writeServiceError(w, s.logger, err, "Failed to read resource history.")
		return
	}

	if len(rows) == 0 {
		writeJSON(w, s.logger, nethttp.StatusNotFound, errorResponse{Code: codeNotFound, Error: "No diagnostic history available."})
		return
	}

	profiles := []service.Profile{}
	reason := "Host management access is required to view and capture profiles."

	if subjectFrom(r).CanFleet(authz.HostManage) {
		profiles = s.diagnostics.Profiles(id)
		reason = s.diagnostics.Readiness(r.Context(), id, rows[len(rows)-1].Generation)
	}

	writeJSON(w, s.logger, nethttp.StatusOK, map[string]any{"samples": rows, "ready": reason == "", "reason": reason, "profiles": profiles})
}

func (s *Server) handleProcessRanking(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "private, no-store")

	rows, partial, err := s.diagnostics.Processes(r.Context(), r.PathValue("id"), r.URL.Query().Get("generation"))
	if errors.Is(err, procstats.ErrBusy) {
		w.Header().Set("Retry-After", "5")
		writeJSON(w, s.logger, nethttp.StatusTooManyRequests, errorResponse{Code: "process_busy", Error: "Wait five seconds between process samples."})

		return
	}

	if err != nil {
		writeJSON(w, s.logger, nethttp.StatusConflict, errorResponse{Code: "process_unavailable", Error: "Process data unavailable. Refresh the target."})
		return
	}

	writeJSON(w, s.logger, nethttp.StatusOK, map[string]any{"processes": rows, "truncated": partial})
}

func (s *Server) handleProfileStart(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	r.Body = nethttp.MaxBytesReader(w, r.Body, 1024)

	body, ok := decodeBody[struct {
		Generation string `json:"generation"`
	}](w, s.logger, r)
	if !ok {
		return
	}

	identity, _ := identityFrom(r)

	result, err := s.diagnostics.StartProfile(r.Context(), r.PathValue("id"), body.Generation, identity.Username)
	if err != nil {
		writeJSON(w, s.logger, nethttp.StatusConflict, errorResponse{Code: "capture_unavailable", Error: err.Error()})
		return
	}

	writeJSON(w, s.logger, nethttp.StatusAccepted, result)
}

func (s *Server) handleProfileCancel(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	r.Body = nethttp.MaxBytesReader(w, r.Body, 1024)

	body, ok := decodeBody[struct {
		ID string `json:"id"`
	}](w, s.logger, r)
	if !ok {
		return
	}

	identity, _ := identityFrom(r)
	if !s.diagnostics.CancelProfile(r.Context(), r.PathValue("id"), body.ID, identity.Username) {
		writeJSON(w, s.logger, nethttp.StatusNotFound, errorResponse{Code: codeNotFound, Error: "No matching active capture."})
		return
	}

	writeJSON(w, s.logger, nethttp.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleProfileStatus(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "private, no-store")

	if !s.diagnostics.Enabled() {
		writeJSON(w, s.logger, nethttp.StatusNotFound, errorResponse{Code: codeNotFound, Error: "Diagnostics disabled."})
		return
	}

	profiles := s.diagnostics.Profiles(r.PathValue("id"))
	for i := range profiles {
		profiles[i].Stacks = []model.ProfileStack{}
	}

	writeJSON(w, s.logger, nethttp.StatusOK, map[string]any{"profiles": profiles})
}
