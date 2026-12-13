package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/store"
)

type page struct {
	Issued time.Time
	From   time.Time
	Until  time.Time
	Last   string
	ID     int64
}

func (d *Developer) sign(c *toolCall, data []byte) []byte {
	input := c.input
	input.Cursor = ""
	h := hmac.New(sha256.New, []byte(d.signingKey))
	h.Write([]byte(c.verifier + c.event.Action))
	// All fields are JSON primitives.
	payload, _ := json.Marshal(input)
	h.Write(payload)
	h.Write(data)

	return h.Sum(nil)
}

func (d *Developer) bounds(c *toolCall) (page, error) {
	in := c.input
	if in.Cursor != "" {
		var p page

		raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if err != nil || len(raw) <= sha256.Size {
			return p, errDeveloper
		}

		data := raw[sha256.Size:]
		if !hmac.Equal(raw[:sha256.Size], d.sign(c, data)) || json.Unmarshal(data, &p) != nil || time.Since(p.Issued) > 15*time.Minute {
			return p, errDeveloper
		}

		return p, nil
	}

	return logWindow(in)
}

func logWindow(in ToolInput) (page, error) {
	until := time.Now().UTC()

	var err error
	if in.Before != "" {
		until, err = time.Parse(time.RFC3339, in.Before)
		if err != nil || until.After(time.Now()) {
			return page{}, errDeveloper
		}
	}

	from := until.Add(-15 * time.Minute)
	if in.After != "" {
		from, err = time.Parse(time.RFC3339, in.After)
		if err != nil || !from.Before(until) || until.Sub(from) > 24*time.Hour {
			return page{}, errDeveloper
		}
	}

	return page{From: from.UTC(), Until: until.UTC()}, nil
}

func (d *Developer) developerLogs(ctx context.Context, c *toolCall) (any, error) {
	in := c.input
	if in.Source == "" {
		in.Source = developerSDK
	}

	if !c.grant.Logs || in.Limit < 0 || in.Limit > 200 || !sourceAllowed(c, in) {
		return nil, errDeveloper
	}

	p, err := d.bounds(c)
	if err != nil {
		return nil, err
	}

	c.event.After = p.From.Format(time.RFC3339Nano)
	c.event.Before = p.Until.Format(time.RFC3339Nano)

	q := store.DeveloperQuery{Source: in.Source, Services: in.Services, Trace: in.Trace, Level: in.Level, Event: in.Event, From: p.From, Until: p.Until, CursorTime: p.Last, CursorID: p.ID, Limit: in.Limit, Summary: c.event.Action == "summarize_logs"}
	if q.Limit == 0 {
		q.Limit = 50
	}

	if q.Summary && in.Cursor != "" {
		return nil, errDeveloper
	}

	q.Events = slices.Clone(c.manifest[in.Services[0]].Events)
	for _, id := range in.Services {
		q.Events = slices.DeleteFunc(q.Events, func(event string) bool { return !slices.Contains(c.manifest[id].Events, event) })
	}

	if !q.Summary && q.Source == developerSDK {
		q.Routes = make(map[string][]string)
		q.ErrorCodes = make(map[string][]string)

		for _, id := range in.Services {
			q.Routes[id] = c.manifest[id].Routes
			q.ErrorCodes[id] = c.manifest[id].ErrorCodes
		}
	}

	levels, err := normalizeSDKLogLevels(in.Level)
	if err != nil {
		return nil, err
	}

	q.Level = strings.Join(levels, ",")

	rows, err := d.records.Signals(ctx, q)
	if err != nil {
		return nil, err
	}

	return d.results(ctx, c, q, rows)
}

func (d *Developer) results(ctx context.Context, c *toolCall, q store.DeveloperQuery, rows []store.Signal) (any, error) {
	truncated := len(rows) > q.Limit
	if truncated {
		rows = rows[:q.Limit]
	}

	var cursor string

	if truncated && !q.Summary {
		last := rows[len(rows)-1]

		data, err := json.Marshal(page{Issued: time.Now().UTC(), From: q.From, Until: q.Until, Last: last.Time, ID: last.ID})
		if err != nil {
			return nil, err
		}

		cursor = base64.RawURLEncoding.EncodeToString(append(d.sign(c, data), data...))
	}

	coverage := map[string]any{}

	for _, id := range q.Services {
		at, err := d.records.LastSignal(ctx, id, q.Source)
		if err != nil {
			return nil, err
		}

		status := "unavailable"
		if ts, parseErr := time.Parse(time.RFC3339Nano, at); parseErr == nil {
			status = inventoryCurrent
			if time.Since(ts) > 5*time.Minute || ts.After(time.Now()) {
				status = inventoryStale
			}
		}

		coverage[id] = map[string]string{"latest": at, "status": status}
	}

	links := map[string]string{}

	for _, id := range q.Services {
		params := url.Values{"service_id": {id}, sourceField: {q.Source}, "start": {c.event.After}, "end": {c.event.Before}}
		links[id] = "#/logs?" + params.Encode()
	}

	c.event.Count = len(rows)

	return map[string]any{"rows": rows, "coverage": coverage, sourceField: q.Source, "after": c.event.After, "before": c.event.Before, "truncated": truncated, "cursor": cursor, "links": links}, nil
}

func sourceAllowed(c *toolCall, in ToolInput) bool {
	return in.Source == developerSDK || in.Source == "containers" && c.manifest[in.Service].Containers && in.Trace == "" && in.Level == ""
}
