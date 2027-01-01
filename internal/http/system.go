package http

import (
	"errors"
	"log/slog"
	"strconv"
	"time"

	nethttp "net/http"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/service"
)

// maxHistoryHours bounds the history window query.
const maxHistoryHours = 168

// imagesResponse is the daemon image list payload.
type imagesResponse struct {
	DockerPollingDisabled bool                      `json:"docker_polling_disabled,omitempty"`
	Images                []model.ImageView         `json:"images"`
	Freshness             model.CollectionFreshness `json:"freshness"`
	Total                 int                       `json:"total"`
	Page                  int                       `json:"page"`
	PerPage               int                       `json:"per_page"`
	Summary               model.ImageSummary        `json:"summary"`
}

// handleDockerImages lists one filtered, sorted page of cached images.
func (s *Server) handleDockerImages(w nethttp.ResponseWriter, r *nethttp.Request) {
	query, err := parseImageQuery(r.URL.Query())
	if err != nil {
		writeError(w, s.logger, err, err.Error(), "invalid_request", nethttp.StatusBadRequest)

		return
	}

	page := s.system.ImagePage(query)

	writeJSON(w, s.logger, nethttp.StatusOK, imagesResponse{
		DockerPollingDisabled: s.system.DockerPollingDisabled(),
		Images:                page.Images,
		Freshness:             s.system.ImagesFreshness(),
		Total:                 page.Total,
		Page:                  page.Page,
		PerPage:               page.PerPage,
		Summary:               page.Summary,
	})
}

// handlePruneImages removes dangling images only.
func (s *Server) handlePruneImages(w nethttp.ResponseWriter, r *nethttp.Request) {
	report, err := s.system.PruneImages(r.Context())

	detail := imageAuditDetail{Action: imageActionPrune}
	if err == nil {
		detail.Prune = &report
	}

	s.finishImageAction(w, r, detail, report, err)
}

// handleSystem returns the host + daemon + self snapshot.
func (s *Server) handleSystem(w nethttp.ResponseWriter, _ *nethttp.Request) {
	snapshot := struct {
		model.SystemSnapshot
		Cluster  *service.ClusterReport  `json:"cluster,omitempty"`
		Machines []service.MachineStatus `json:"machines,omitempty"`
	}{
		SystemSnapshot: s.system.CachedSnapshot(),
		Machines:       s.machines.Snapshot(time.Now()),
		Cluster:        service.ReadClusterReport(s.clusterFile, time.Now()),
	}

	writeJSON(w, s.logger, nethttp.StatusOK, snapshot)
}

// fleetResponse is the latest-per-container fleet payload.
type fleetResponse struct {
	Containers []model.FleetContainer `json:"containers"`
}

// historyResponse is the bucket-averaged host history payload.
type historyResponse struct {
	Points []model.HistoryPoint `json:"points"`
}

type historySeriesResponse struct {
	Series map[string][]model.HistoryPoint `json:"series"`
}

// handleSystemHistory returns bucket-averaged host points over a trailing window.
func (s *Server) handleSystemHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	hours, ok := historyHours(w, s.logger, r)
	if !ok {
		return
	}

	metric := r.URL.Query().Get("metric")
	if metric == "all" {
		series, err := s.sampler.HostHistorySeries(r.Context(), hours)
		if err != nil {
			writeServiceError(w, s.logger, err, "failed to load host history")

			return
		}

		writeJSON(w, s.logger, nethttp.StatusOK, historySeriesResponse{Series: series})

		return
	}

	points, err := s.sampler.HostHistory(r.Context(), metric, hours)
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to load host history")

		return
	}

	writeJSON(w, s.logger, nethttp.StatusOK, historyResponse{Points: points})
}

// historyHours parses the history window query, writing 400 on failure.
func historyHours(w nethttp.ResponseWriter, logger *slog.Logger, r *nethttp.Request) (int, bool) {
	hours, err := parseHistoryHours(r.URL.Query().Get("hours"))
	if err != nil {
		writeError(w, logger, err, "invalid hours (want 1-168)", "invalid_request", nethttp.StatusBadRequest)

		return 0, false
	}

	return hours, true
}

// parseHistoryHours parses the history window; empty selects the
// default and values above the max clamp.
func parseHistoryHours(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}

	hours, err := strconv.Atoi(raw)
	if err != nil || hours < 1 {
		return 0, errors.New("hours out of range")
	}

	if hours > maxHistoryHours {
		return maxHistoryHours, nil
	}

	return hours, nil
}
