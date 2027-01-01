package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"

	nethttp "net/http"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/service"
)

// Image audit verbs recorded under model.AuditImageAction.
const (
	imageActionPrune  = "prune"
	imageActionDelete = "delete"
	imageActionTag    = "tag"
	imageActionUntag  = "untag"
)

var (
	imageSorts    = []string{model.ImageSortCreated, model.ImageSortSize, model.ImageSortName, model.ImageSortContainers}
	imageOrders   = []string{model.ImageOrderAsc, model.ImageOrderDesc}
	imageStatuses = []string{
		model.ImageStatusAll, model.ImageStatusInUse, model.ImageStatusUnused, model.ImageStatusDangling,
	}
)

// tagImageRequest is the add-a-name body.
type tagImageRequest struct {
	Tag string `json:"tag"`
}

// imageAuditDetail is the JSON detail of one image audit entry.
type imageAuditDetail struct {
	Action string                `json:"action"`
	Image  string                `json:"image,omitempty"`
	Prune  *model.ImagePruneView `json:"prune,omitempty"`
	Tag    string                `json:"tag,omitempty"`
}

// parseImageQuery reads the list query; the error text is user-facing.
func parseImageQuery(values url.Values) (model.ImageQuery, error) {
	query := model.ImageQuery{
		Page:    1,
		PerPage: service.DefaultImagePerPage,
		Q:       values.Get("q"),
		Sort:    model.ImageSortCreated,
		Order:   model.ImageOrderDesc,
		Status:  model.ImageStatusAll,
	}

	if raw := values.Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 {
			return query, errors.New("page must be a whole number of 1 or more")
		}

		query.Page = page
	}

	if raw := values.Get("per_page"); raw != "" {
		perPage, err := strconv.Atoi(raw)
		if err != nil || perPage < 1 || perPage > service.MaxImagePerPage {
			return query, fmt.Errorf("per_page must be between 1 and %d", service.MaxImagePerPage)
		}

		query.PerPage = perPage
	}

	choices := []struct {
		key     string
		allowed []string
		target  *string
	}{
		{key: "sort", allowed: imageSorts, target: &query.Sort},
		{key: "order", allowed: imageOrders, target: &query.Order},
		{key: "status", allowed: imageStatuses, target: &query.Status},
	}

	for _, choice := range choices {
		raw := values.Get(choice.key)
		if raw == "" {
			continue
		}

		if !slices.Contains(choice.allowed, raw) {
			return query, fmt.Errorf("%s must be one of %v", choice.key, choice.allowed)
		}

		*choice.target = raw
	}

	return query, nil
}

// handleDeleteImage removes one image no container uses.
func (s *Server) handleDeleteImage(w nethttp.ResponseWriter, r *nethttp.Request) {
	id := r.PathValue("id")
	result, err := s.system.DeleteImage(r.Context(), id)

	s.finishImageAction(w, r, imageAuditDetail{Action: imageActionDelete, Image: id}, result, err)
}

// handleTagImage adds a name to an image.
func (s *Server) handleTagImage(w nethttp.ResponseWriter, r *nethttp.Request) {
	id := r.PathValue("id")

	body, ok := decodeBody[tagImageRequest](w, s.logger, r)
	if !ok {
		s.auditImageAction(r.Context(), r, imageAuditDetail{Action: imageActionTag, Image: id}, model.AuditFailure)

		return
	}

	result, err := s.system.TagImage(r.Context(), id, body.Tag)

	s.finishImageAction(w, r, imageAuditDetail{Action: imageActionTag, Image: id, Tag: body.Tag}, result, err)
}

// handleUntagImage removes one name from an image.
func (s *Server) handleUntagImage(w nethttp.ResponseWriter, r *nethttp.Request) {
	id := r.PathValue("id")
	tag := r.URL.Query().Get("tag")
	result, err := s.system.UntagImage(r.Context(), id, tag)

	s.finishImageAction(w, r, imageAuditDetail{Action: imageActionUntag, Image: id, Tag: tag}, result, err)
}

// finishImageAction audits the attempt, then writes the result or error.
func (s *Server) finishImageAction(
	w nethttp.ResponseWriter,
	r *nethttp.Request,
	detail imageAuditDetail,
	result any,
	err error,
) {
	outcome := model.AuditSuccess
	if err != nil {
		outcome = model.AuditFailure
	}

	s.auditImageAction(r.Context(), r, detail, outcome)

	if err != nil {
		writeServiceError(w, s.logger, err, "Something went wrong talking to Docker. Try again in a moment.")

		return
	}

	writeJSON(w, s.logger, nethttp.StatusOK, result)
}

// auditImageAction records one image change attempt. An audit failure
// is logged; the daemon change already happened and is reported.
func (s *Server) auditImageAction(ctx context.Context, r *nethttp.Request, detail imageAuditDetail, outcome string) {
	identity, ok := identityFrom(r)
	if !ok {
		s.logger.Error("image audit actor missing", "action", detail.Action)

		return
	}

	encoded, err := json.Marshal(detail)
	if err != nil {
		s.logger.Error("encoding image audit", "error", err)

		return
	}

	record := model.AuditRecord{
		Actor: identity.Username, Action: model.AuditImageAction, Result: outcome, Detail: string(encoded),
	}
	if _, err := s.audit.Record(ctx, record); err != nil {
		s.logger.Error("image audit failed", "error", err)
	}
}
