package service

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

const unknownHTTPDimension = "other"

type httpLogSource struct {
	logs      *store.LogStore
	serviceID string
	cursor    model.CollectorCursor
}

// NewHTTPLogSource reads existing Docker log rows without a second daemon poll.
// Only observations from complete structured HTTP records reach performance storage.
func NewHTTPLogSource(logs *store.LogStore, serviceID string, cursor model.CollectorCursor) HTTPSource {
	return &httpLogSource{logs: logs, serviceID: serviceID, cursor: cursor}
}

func (s *httpLogSource) Read(ctx context.Context) ([]model.HTTPObservation, model.CollectorCursor, error) {
	cursor := s.cursor

	lines, err := s.logs.TimingLines(ctx, s.serviceID, cursor.Offset)
	if err != nil {
		return nil, cursor, err
	}

	cursor.Identity = httpLogEngine

	var observations []model.HTTPObservation

	for _, line := range lines {
		cursor.Offset = line.ID

		observation, ok := parseHTTPLog(line)
		if !ok {
			continue
		}

		observations = append(observations, observation)

		if line.Ts.After(cursor.LastRecordedAt) {
			cursor.LastRecordedAt = line.Ts
		}
	}

	cursor.LastSuccessAt = time.Now().UTC()
	cursor.UpdatedAt = cursor.LastSuccessAt

	return observations, cursor, nil
}

func (s *httpLogSource) Acknowledge(cursor model.CollectorCursor) {
	s.cursor = cursor
}

func parseHTTPLog(line model.LogLine) (model.HTTPObservation, bool) {
	var record struct {
		Request struct {
			Method string `json:"method"`
		} `json:"req"`
		Response struct {
			Status int `json:"statusCode"`
		} `json:"res"`
		Duration *float64 `json:"responseTime"`
	}

	const maxMS = 24 * 60 * 60 * 1000
	if json.Unmarshal([]byte(line.Line), &record) != nil || record.Duration == nil ||
		*record.Duration < 0 || *record.Duration > maxMS || record.Response.Status < 100 || record.Response.Status > 599 {
		return model.HTTPObservation{}, false
	}

	switch record.Request.Method {
	case http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete, http.MethodHead, http.MethodOptions:
		return model.HTTPObservation{
			Timestamp: line.Ts, Method: record.Request.Method, RouteFamily: unknownHTTPDimension,
			Status: record.Response.Status, DurationMS: *record.Duration, Upstream: unknownHTTPDimension,
		}, true
	default:
		return model.HTTPObservation{}, false
	}
}
