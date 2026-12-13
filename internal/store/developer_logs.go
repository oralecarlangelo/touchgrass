package store

import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

// DeveloperQuery is always scoped to explicit IDs and a closed time interval.
type DeveloperQuery struct {
	Source              string
	Services            []string
	Events              []string
	Routes, ErrorCodes  map[string][]string
	Trace, Level, Event string
	From, Until         time.Time
	CursorTime          string
	CursorID            int64
	Limit               int
	Summary             bool
}

// Signal is a fixed projection with no free text or arbitrary attributes.
type Signal struct {
	ID        int64  `json:"-"`
	Time      string `json:"time,omitempty"`
	Service   string `json:"service"`
	Level     string `json:"level"`
	Event     string `json:"event"`
	Status    int    `json:"status,omitempty"`
	Release   string `json:"release,omitempty"`
	Route     string `json:"route,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	Count     int    `json:"count,omitempty"`
}

// Signals filters before grouping and projects only operator-approved categories.
func (s *DeveloperStore) Signals(ctx context.Context, q DeveloperQuery) ([]Signal, error) {
	services, err := json.Marshal(q.Services)
	if err != nil {
		return nil, err
	}

	events, err := json.Marshal(q.Events)
	if err != nil {
		return nil, err
	}

	query := `WITH signals AS (SELECT id,ts,service_id,level,
 CASE WHEN message IN (SELECT value FROM json_each(?)) THEN message ELSE 'other' END category,
 CASE WHEN json_extract(attributes,'$.status.value') BETWEEN 100 AND 599 THEN CAST(json_extract(attributes,'$.status.value') AS INTEGER) ELSE 0 END status,
 CASE WHEN length(release) BETWEEN 7 AND 64 AND release NOT GLOB '*[^0-9a-f]*' THEN substr(release,1,8) ELSE '' END rev,
 coalesce(json_extract(attributes,'$.route.value'),'') route,
 coalesce(json_extract(attributes,'$.errorCode.value'),'') code
 FROM sdk_logs WHERE service_id IN (SELECT value FROM json_each(?)) AND ts>=? AND ts<=?
 AND (?='' OR trace_id=?) AND (?='' OR instr(','||?||',',','||level||',')>0)) `

	args := []any{string(events), string(services), formatFixedTime(q.From), formatFixedTime(q.Until), q.Trace, q.Trace, q.Level, q.Level, q.Event, q.Event}
	if q.Source == "containers" {
		query = `WITH signals AS (SELECT id,ts,service_id,'unknown' level,
 CASE stream WHEN 'stdout' THEN 'stdout' WHEN 'stderr' THEN 'stderr' ELSE 'other' END category,
 0 status,'' rev,'' route,'' code FROM log_lines WHERE service_id IN (SELECT value FROM json_each(?)) AND ts>=? AND ts<=?) `
		args = []any{string(services), formatFixedTime(q.From), formatFixedTime(q.Until), q.Event, q.Event}
	}

	if q.Summary {
		query += `SELECT 0,'',service_id,level,category,status,'',count(*),'','' FROM signals
 WHERE (?='' OR category=?) GROUP BY service_id,level,category,status ORDER BY count(*) DESC,service_id,level,category,status LIMIT ?`
	} else {
		query += `SELECT id,ts,service_id,level,category,status,rev,0,route,code FROM signals WHERE (?='' OR category=?)
 AND (?='' OR (ts,id)<(?,?)) ORDER BY ts DESC,id DESC LIMIT ?`

		args = append(args, q.CursorTime, q.CursorTime, q.CursorID)
	}

	return queryRows(ctx, s.db.read, rowQuery[Signal]{what: "developer signals", query: query, args: append(args, q.Limit+1), scan: func(r scanner) (Signal, error) {
		var line Signal

		var route, code string

		err := r.Scan(&line.ID, &line.Time, &line.Service, &line.Level, &line.Event, &line.Status, &line.Release, &line.Count, &route, &code)
		if line.Event != "other" && slices.Contains(q.Routes[line.Service], route) {
			line.Route = route
		}

		if line.Event != "other" && slices.Contains(q.ErrorCodes[line.Service], code) {
			line.ErrorCode = code
		}

		return line, err
	}})
}

// LastSignal reads the unfiltered source watermark independently of the search.
func (s *DeveloperStore) LastSignal(ctx context.Context, id, source string) (string, error) {
	query := "SELECT coalesce(max(ts),'') FROM sdk_logs WHERE service_id=?"
	if source == "containers" {
		query = "SELECT coalesce(max(ts),'') FROM log_lines WHERE service_id=?"
	}

	var at string

	err := s.db.read.QueryRowContext(ctx, query, id).Scan(&at)

	return at, err
}
