package http

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	nethttp "net/http"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

type containerRiskCounts struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
}

// containerListItem preserves the original fleet fields while adding durable
// identity, lifecycle, classification, and nullable live metrics.
type containerListItem struct {
	ID             string                        `json:"id,omitempty"`
	Name           string                        `json:"name"`
	Project        string                        `json:"project"`
	Managed        bool                          `json:"managed"`
	ServiceID      string                        `json:"service_id,omitempty"`
	State          string                        `json:"state"`
	Status         string                        `json:"status,omitempty"`
	Classification model.ContainerClassification `json:"classification"`
	Current        bool                          `json:"current"`
	Present        bool                          `json:"present"`
	Health         string                        `json:"health"`
	CPUPercent     *float64                      `json:"cpu_percent"`
	MemBytes       *uint64                       `json:"mem_bytes"`
	MemLimit       *uint64                       `json:"mem_limit"`
	Restarts       *int                          `json:"restarts"`
	SampledAt      *time.Time                    `json:"sampled_at,omitempty"`
	FirstSeenAt    *time.Time                    `json:"first_seen_at,omitempty"`
	LastSeenAt     *time.Time                    `json:"last_seen_at,omitempty"`
	AbsentAt       *time.Time                    `json:"absent_at,omitempty"`
	RiskCounts     containerRiskCounts           `json:"risk_counts"`
}

type collectorFreshness struct {
	ReconciledAt      *time.Time `json:"reconciled_at"`
	Complete          bool       `json:"complete"`
	Stale             bool       `json:"stale"`
	LastErrorCategory string     `json:"last_error_category,omitempty"`
	ObservedCount     int        `json:"observed_count"`
}

type projectCoverageResponse struct {
	AsOf     time.Time               `json:"as_of"`
	Projects []model.ProjectCoverage `json:"projects"`
}

type containerListResponse struct {
	Coverage   *projectCoverageResponse `json:"coverage,omitempty"`
	Containers []containerListItem      `json:"containers"`
	Freshness  collectorFreshness       `json:"freshness"`
}

type containerSummaryResponse struct {
	model.InventoryPosture

	Freshness collectorFreshness `json:"freshness"`
}

type safeInspectionResponse struct {
	CoverageComplete bool              `json:"coverage_complete"`
	User             string            `json:"user"`
	EntrypointHash   string            `json:"entrypoint_hash,omitempty"`
	CommandHash      string            `json:"command_hash,omitempty"`
	Privileged       bool              `json:"privileged"`
	ReadonlyRootFS   bool              `json:"readonly_root_fs"`
	CapAdd           []string          `json:"cap_add"`
	PIDMode          string            `json:"pid_mode,omitempty"`
	IPCMode          string            `json:"ipc_mode,omitempty"`
	NetworkMode      string            `json:"network_mode,omitempty"`
	RestartPolicy    string            `json:"restart_policy,omitempty"`
	MemoryBytes      int64             `json:"memory_bytes,omitempty"`
	NanoCPUs         int64             `json:"nano_cpus,omitempty"`
	PIDsLimit        *int64            `json:"pids_limit,omitempty"`
	Mounts           []model.SafeMount `json:"mounts"`
	HasDockerSocket  bool              `json:"has_docker_socket"`
}

type containerDetailResponse struct {
	Container  containerListItem      `json:"container"`
	Image      string                 `json:"image"`
	ImageID    string                 `json:"image_id"`
	Inspection safeInspectionResponse `json:"inspection"`
}

type ignoreContainerRequest struct {
	Reason      string     `json:"reason"`
	ExpiresAt   *time.Time `json:"expires_at"`
	NonExpiring bool       `json:"non_expiring"`
}

func (s *Server) handleContainers(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.URL.Query().Get("view") == "summary" {
		s.handleContainerSummary(w, r)

		return
	}

	query, ok := parseContainerQuery(w, s, r)
	if !ok {
		return
	}

	instances, err := s.fleetInventory.Containers(r.Context(), query)
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to load container inventory")
		return
	}
	summary, err := s.fleetInventory.Summary(r.Context())
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to load container freshness")
		return
	}

	items := make([]containerListItem, 0, len(instances))
	containerIDs := make([]string, 0, len(instances))
	for _, instance := range instances {
		containerIDs = append(containerIDs, instance.ID)
	}
	risks, err := s.security.ActiveRiskCounts(r.Context(), containerIDs)
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to load container risk counts")
		return
	}
	for _, instance := range instances {
		item := listItem(instance)
		counts := risks[instance.ID]
		item.RiskCounts = containerRiskCounts{
			Critical: counts[model.SecuritySeverityCritical], High: counts[model.SecuritySeverityHigh],
			Medium: counts[model.SecuritySeverityMedium], Low: counts[model.SecuritySeverityLow],
		}
		items = append(items, item)
	}
	// Databases upgraded before the first reconciliation can still expose their
	// legacy samples. Once a reconciliation timestamp exists, inventory is the
	// sole authority, including an intentionally empty daemon.
	useLegacyInventory := query.Project == nil && query.Search == "" && query.Filter == "" &&
		query.Sort != "cpu" && query.Sort != "project"
	if len(items) == 0 && summary.ReconciledAt == nil && s.sampler != nil && useLegacyInventory {
		legacy, legacyErr := s.sampler.FleetContainers(r.Context())
		if legacyErr != nil {
			writeServiceError(w, s.logger, legacyErr, "failed to load legacy fleet containers")
			return
		}
		for _, item := range legacy {
			items = append(items, legacyListItem(item))
		}
	}

	response := containerListResponse{Containers: items, Freshness: containerFreshness(summary)}

	if r.URL.Query().Get("coverage") == "projects" {
		now := time.Now().UTC()

		projects, err := s.fleetInventory.ProjectCoverage(r.Context(), now)
		if err != nil {
			writeServiceError(w, s.logger, err, "failed to load project coverage")

			return
		}

		response.Coverage = &projectCoverageResponse{AsOf: now, Projects: projects}
	}

	writeJSON(w, s.logger, nethttp.StatusOK, response)
}

func (s *Server) handleContainerSummary(w nethttp.ResponseWriter, r *nethttp.Request) {
	summary, posture, err := s.fleetInventory.PostureSummary(r.Context())
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to load container summary")

		return
	}

	writeJSON(w, s.logger, nethttp.StatusOK, containerSummaryResponse{
		InventoryPosture: posture,
		Freshness:        containerFreshness(summary),
	})
}

func containerFreshness(summary model.InventorySummary) collectorFreshness {
	return collectorFreshness{
		ReconciledAt: summary.ReconciledAt, Complete: summary.Complete, Stale: summary.Stale,
		LastErrorCategory: summary.LastErrorCategory, ObservedCount: summary.ObservedCount,
	}
}

func (s *Server) handleContainer(w nethttp.ResponseWriter, r *nethttp.Request) {
	instance, err := s.fleetInventory.Container(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrContainerNotFound) {
		writeError(w, s.logger, err, "container not found", "not_found", nethttp.StatusNotFound)
		return
	}
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to load container")
		return
	}
	inspection := instance.Inspection
	writeJSON(w, s.logger, nethttp.StatusOK, containerDetailResponse{
		Container: listItem(instance), Image: instance.Image, ImageID: instance.ImageID,
		Inspection: safeInspectionResponse{
			CoverageComplete: inspection.CoverageComplete,
			User:             inspection.User, EntrypointHash: inspection.EntrypointHash,
			CommandHash: inspection.CommandHash, Privileged: inspection.Privileged,
			ReadonlyRootFS: inspection.ReadonlyRootFS, CapAdd: nonNilStrings(inspection.CapAdd),
			PIDMode: inspection.PIDMode, IPCMode: inspection.IPCMode, NetworkMode: inspection.NetworkMode,
			RestartPolicy: inspection.RestartPolicy, MemoryBytes: inspection.MemoryBytes,
			NanoCPUs: inspection.NanoCPUs, PIDsLimit: inspection.PIDsLimit,
			Mounts: nonNilMounts(inspection.Mounts), HasDockerSocket: inspection.HasDockerSocket,
		},
	})
}

func (s *Server) handleApproveContainer(w nethttp.ResponseWriter, r *nethttp.Request) {
	baseline, err := s.fleetInventory.ApproveContainer(r.Context(), r.PathValue("id"), requestActor(r))
	if errors.Is(err, store.ErrContainerNotFound) {
		writeError(w, s.logger, err, "container not found", "not_found", nethttp.StatusNotFound)
		return
	}
	if err != nil {
		writeServiceError(w, s.logger, err, "failed to approve container")
		return
	}
	writeJSON(w, s.logger, nethttp.StatusOK, baseline)
}

func (s *Server) handleIgnoreContainer(w nethttp.ResponseWriter, r *nethttp.Request) {
	body, ok := decodeBody[ignoreContainerRequest](w, s.logger, r)
	if !ok {
		return
	}
	ignored, err := s.fleetInventory.IgnoreContainer(r.Context(), model.ContainerIgnore{
		ContainerID: r.PathValue("id"), Reason: body.Reason, ExpiresAt: body.ExpiresAt,
		NonExpiring: body.NonExpiring, Actor: requestActor(r),
	})
	if errors.Is(err, store.ErrContainerNotFound) {
		writeError(w, s.logger, err, "container not found", "not_found", nethttp.StatusNotFound)
		return
	}
	if err != nil {
		writeError(w, s.logger, err, "invalid ignore request", "invalid_request", nethttp.StatusBadRequest)
		return
	}
	writeJSON(w, s.logger, nethttp.StatusOK, ignored)
}

func parseContainerQuery(w nethttp.ResponseWriter, s *Server, r *nethttp.Request) (model.ContainerQuery, bool) {
	search, filter, ok := containerSearch(w, s, r)
	if !ok {
		return model.ContainerQuery{}, false
	}

	query := model.ContainerQuery{
		State: r.URL.Query().Get("state"), ServiceID: r.URL.Query().Get("service_id"),
		Sort: r.URL.Query().Get("sort"), Search: search, Filter: filter,
	}
	if r.URL.Query().Has("project") {
		project := r.URL.Query().Get("project")
		query.Project = &project
	}

	if classification := r.URL.Query().Get("classification"); classification != "" {
		query.Classification = model.ContainerClassification(classification)
		switch query.Classification {
		case model.ContainerClassificationManaged, model.ContainerClassificationApprovedObserved,
			model.ContainerClassificationUnknown, model.ContainerClassificationIgnored,
			model.ContainerClassificationMissingExpected:
		case model.ContainerClassificationUnspecified:
			writeError(w, s.logger, errors.New("invalid classification"), "invalid classification", "invalid_request", nethttp.StatusBadRequest)
			return model.ContainerQuery{}, false
		}
	}
	var err error
	if query.Limit, err = optionalNonNegativeInt(r.URL.Query().Get("limit")); err != nil {
		writeError(w, s.logger, err, "invalid limit", "invalid_request", nethttp.StatusBadRequest)
		return model.ContainerQuery{}, false
	}
	if query.Offset, err = optionalNonNegativeInt(r.URL.Query().Get("offset")); err != nil {
		writeError(w, s.logger, err, "invalid offset", "invalid_request", nethttp.StatusBadRequest)
		return model.ContainerQuery{}, false
	}
	if raw := r.URL.Query().Get("include_historical"); raw != "" {
		query.IncludeHistorical, err = strconv.ParseBool(raw)
		if err != nil {
			writeError(w, s.logger, err, "invalid include_historical", "invalid_request", nethttp.StatusBadRequest)
			return model.ContainerQuery{}, false
		}
	}
	if _, err := containerSort(query.Sort); err != nil {
		writeError(w, s.logger, err, "invalid sort", "invalid_request", nethttp.StatusBadRequest)
		return model.ContainerQuery{}, false
	}
	return query, true
}

func containerSearch(w nethttp.ResponseWriter, s *Server, r *nethttp.Request) (string, string, bool) {
	params := r.URL.Query()

	search := strings.TrimSpace(params.Get("q"))
	if utf8.RuneCountInString(search) > 128 {
		writeError(w, s.logger, errors.New("query is too long"), "container search is limited to 128 characters", "invalid_request", nethttp.StatusBadRequest)

		return "", "", false
	}

	filter := params.Get("filter")
	switch filter {
	case "all":
		filter = ""
	case "", "running", "stopped", "unknown", "risky":
	default:
		writeError(w, s.logger, errors.New("unknown filter"), "invalid container filter", "invalid_request", nethttp.StatusBadRequest)

		return "", "", false
	}

	return search, filter, true
}

func containerSort(value string) (string, error) {
	switch value {
	case "", "name", "last_seen", "state", "cpu", "project":
		return value, nil
	default:
		return "", errors.New("unknown container sort")
	}
}

func optionalNonNegativeInt(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return 0, errors.New("want non-negative integer")
	}
	return value, nil
}

func listItem(instance model.ContainerInstance) containerListItem {
	classification := instance.Classification
	return containerListItem{
		ID: instance.ID, Name: instance.Name, Project: instance.ComposeProject,
		Managed: classification == model.ContainerClassificationManaged, ServiceID: instance.ServiceID,
		State: instance.State, Status: instance.Status, Classification: classification,
		Current: instance.Current, Present: instance.Present, Health: containerHealth(instance),
		CPUPercent: instance.CPUPercent, MemBytes: instance.MemBytes, MemLimit: instance.MemLimit,
		Restarts: instance.Restarts, SampledAt: instance.SampledAt, FirstSeenAt: &instance.FirstSeenAt, LastSeenAt: &instance.LastSeenAt,
		AbsentAt: instance.AbsentAt,
	}
}

func legacyListItem(item model.FleetContainer) containerListItem {
	classification := model.ContainerClassificationUnknown
	if item.Managed {
		classification = model.ContainerClassificationManaged
	}
	cpu, memory, limit, restarts, sampled := item.CPUPercent, item.MemBytes, item.MemLimit, item.Restarts, item.SampledAt
	return containerListItem{
		ID: item.ID, Name: item.Name, Project: item.Project, Managed: item.Managed,
		ServiceID: item.ServiceID, State: item.State, Classification: classification,
		Current: true, Present: true, Health: "unknown", CPUPercent: &cpu, MemBytes: &memory,
		MemLimit: &limit, Restarts: &restarts, SampledAt: &sampled,
	}
}

func containerHealth(instance model.ContainerInstance) string {
	if !instance.Present {
		return "absent"
	}
	if instance.State == "running" {
		return "running"
	}
	return instance.State
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func nonNilMounts(values []model.SafeMount) []model.SafeMount {
	if values == nil {
		return []model.SafeMount{}
	}
	return values
}
