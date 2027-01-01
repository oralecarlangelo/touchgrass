package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// ToolInput deliberately has no value, URL, shell or free-text field.
type ToolInput struct {
	Service        string   `json:"service,omitempty"`
	Services       []string `json:"services,omitempty"`
	Environment    string   `json:"environment,omitempty"`
	Source         string   `json:"source,omitempty"`
	After          string   `json:"after,omitempty"`
	Before         string   `json:"before,omitempty"`
	Level          string   `json:"level,omitempty"`
	Event          string   `json:"event,omitempty"`
	Trace          string   `json:"trace_id,omitempty"`
	Limit          int      `json:"limit,omitempty"`
	Cursor         string   `json:"cursor,omitempty"`
	Name           string   `json:"name,omitempty"`
	Revision       string   `json:"revision,omitempty"`
	Classification string   `json:"classification,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	Operation      string   `json:"operation,omitempty"`
	Key            string   `json:"idempotency_key,omitempty"`
	ID             string   `json:"id,omitempty"`
}

type toolCall struct {
	grant    store.Grant
	manifest map[string]Manifest
	input    ToolInput
	event    store.AccessEvent
	verifier string
}

// Call authenticates and charges each individual invocation.
func (d *Developer) Call(ctx context.Context, token, tool string, in ToolInput) (any, error) {
	if !strings.HasPrefix(token, "tgd_") || len(token) < 56 || len(token) > 256 || !safeID.MatchString(tool) {
		return nil, errDeveloper
	}

	c := toolCall{input: in, verifier: digest(token)}

	g, err := d.records.Lookup(ctx, c.verifier)
	if err != nil {
		return nil, errDeveloper
	}

	c.grant = g
	c.event = store.AccessEvent{Actor: g.Subject, GrantID: g.ID, Action: tool, Request: rand.Text(), Result: "denied"}
	c.manifest, err = d.manifests()

	var out any
	if err == nil && d.check(ctx, g, c.manifest) == nil && (in.Environment == "" || in.Environment == g.Environment) {
		out, err = d.dispatch(ctx, &c)
	} else {
		err = errDeveloper
	}

	if err == nil {
		c.event.Result = "ok"
	}

	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()

	if auditErr := d.records.Record(auditCtx, c.event); auditErr != nil {
		return nil, auditErr
	}

	return out, err
}

func (d *Developer) dispatch(ctx context.Context, c *toolCall) (any, error) {
	in, g := c.input, c.grant

	tool := c.event.Action
	if tool == "identity" {
		return model.DeveloperIdentity{ID: g.ID, Label: g.Label, Environment: g.Environment, Services: g.Services, Expires: g.Expires, Logs: g.Logs, Diagnostics: g.Diagnostics, Metadata: g.Metadata, Propose: g.Propose}, nil
	}

	if tool == "list_services" {
		return d.listGranted(ctx, c)
	}

	if tool == "get_trace" {
		if len(in.Services) == 0 || len(in.Services) > 16 || !safeID.MatchString(in.Trace) {
			return nil, errDeveloper
		}

		for _, id := range in.Services {
			if !slices.Contains(g.Services, id) {
				return nil, errDeveloper
			}
		}

		c.event.Target = strings.Join(in.Services, ",")

		return d.developerLogs(ctx, c)
	}

	if !slices.Contains(g.Services, in.Service) {
		return nil, errDeveloper
	}

	c.event.Target = in.Service

	switch tool {
	case "diagnose_service":
		return d.diagnose(ctx, c)
	case "search_logs", "summarize_logs":
		c.input.Services = []string{in.Service}
		return d.developerLogs(ctx, c)
	case "get_env_status", "propose_env_change", "get_change_status":
		return d.configuration(ctx, c)
	default:
		return nil, errDeveloper
	}
}

func freshness(m Manifest) string {
	if m.ObservedAt == 0 {
		return inventoryUnknown
	}

	age := time.Now().Unix() - m.ObservedAt
	if age < 0 || age > 300 {
		return inventoryStale
	}

	return inventoryCurrent
}

func (d *Developer) configuration(ctx context.Context, c *toolCall) (any, error) {
	in, g := c.input, c.grant
	if !g.Metadata {
		return nil, errDeveloper
	}

	if c.event.Action == "get_change_status" {
		return d.changeStatus(ctx, in, g)
	}

	m := c.manifest[in.Service]

	r, ok := m.Entries[in.Name]
	if !ok {
		return nil, errDeveloper
	}

	state := inventoryUnknown
	if freshness(m) == inventoryCurrent && r.Present != nil {
		state = settingMissing
		if *r.Present {
			state = "present"
		}
	}

	if c.event.Action == "get_env_status" {
		return map[string]any{"name": in.Name, "required": true, "state": state, "owner": m.Owner, "classification": r.Classification, "phase": r.Phase, "revision": m.Revision, "coverage": freshness(m), "observed_at": m.ObservedAt}, nil
	}

	if !canPropose(c, state, r) {
		return nil, errDeveloper
	}

	row := store.Change{Subject: g.Subject, SubjectID: g.SubjectID, Service: in.Service, Name: in.Name, Environment: g.Environment, Revision: m.Revision, Phase: r.Phase, Classification: r.Classification, Reason: in.Reason, Operation: in.Operation, ID: rand.Text(), Created: time.Now().Unix()}

	saved, err := d.records.Propose(ctx, row, in.Key)
	if err != nil {
		return nil, err
	}

	row.AppliedRevision, row.AppliedAt = saved.AppliedRevision, saved.AppliedAt

	row.ID, row.Created, row.State, row.Reviewer, row.Evidence = saved.ID, saved.Created, saved.State, saved.Reviewer, saved.Evidence
	if row != saved {
		return nil, errDeveloper
	}

	return map[string]any{"request": saved, "review": "#/keys", "owner": m.Owner, "impact": map[string]string{"build": "rebuild", "runtime": "restart"}[r.Phase]}, nil
}

func (d *Developer) review(ctx context.Context, actor, id string, in Management) error {
	u, err := d.users.ByUsername(ctx, actor)
	if err != nil {
		return err
	}

	row, err := d.records.Change(ctx, id)
	if err != nil || u.ID == row.SubjectID || row.Reviewer != 0 && row.Reviewer != u.ID {
		return errDeveloper
	}

	transitions := map[string][]string{"requested": {reviewedState, "rejected", "superseded"}, reviewedState: {appliedState, "superseded", "rejected"}, appliedState: {"verified", rolledBackState}, "verified": {rolledBackState}}
	if !slices.Contains(transitions[row.State], in.Next) || !safeID.MatchString(in.Evidence) {
		return errDeveloper
	}

	if slices.Contains([]string{reviewedState, "verified", appliedState, rolledBackState}, in.Next) {
		if err = d.checkRevision(&row, in.Next); err != nil {
			return err
		}
	}

	row.Reviewer = u.ID
	row.Evidence = in.Evidence

	return d.records.Transition(ctx, row, in.Next)
}

func (d *Developer) checkRevision(row *store.Change, next string) error {
	inventory, err := d.manifests()
	if err != nil {
		return err
	}

	m := inventory[row.Service]

	r := m.Entries[row.Name]
	if !matchesReport(m, r, *row) {
		return errDeveloper
	}

	if next == reviewedState {
		if m.Revision != row.Revision || *r.Present != (row.Operation == updateOperation) {
			return errDeveloper
		}

		return nil
	}

	return checkAppliedEvidence(m, r, row, next)
}

func checkAppliedEvidence(m Manifest, r Requirement, row *store.Change, next string) error {
	if next == rolledBackState {
		if *r.Present != (row.Operation == updateOperation) || m.ObservedAt <= row.AppliedAt || m.Revision == row.AppliedRevision {
			return errDeveloper
		}

		return nil
	}

	if m.Revision == row.Revision || !*r.Present || m.ObservedAt <= row.Created {
		return errors.New("new owner evidence required")
	}

	if next == appliedState {
		row.AppliedRevision = m.Revision
		row.AppliedAt = m.ObservedAt
	} else if m.Revision != row.AppliedRevision || m.ObservedAt < row.AppliedAt {
		return errDeveloper
	}

	return nil
}

func (d *Developer) changeStatus(ctx context.Context, in ToolInput, g store.Grant) (any, error) {
	row, err := d.records.Change(ctx, in.ID)
	if err != nil || !g.Propose || row.SubjectID != g.SubjectID || row.Service != in.Service || row.Environment != g.Environment {
		return nil, errDeveloper
	}

	return row, nil
}

func canPropose(c *toolCall, state string, r Requirement) bool {
	in, g := c.input, c.grant

	m := c.manifest[in.Service]
	if !g.Propose || in.Environment != g.Environment || in.Revision != m.Revision || in.Classification != r.Classification {
		return false
	}

	if !safeID.MatchString(in.Key) || !slices.Contains([]string{settingMissing, "rotation", "configuration"}, in.Reason) {
		return false
	}

	if (state != settingMissing || in.Operation != createAction) && (state != "present" || in.Operation != updateOperation) {
		return false
	}

	return true
}

func (d *Developer) listGranted(ctx context.Context, c *toolCall) (any, error) {
	g := c.grant
	rows := []map[string]any{}

	for _, id := range g.Services {
		m := c.manifest[id]

		def, err := d.services.Get(ctx, id)
		if err != nil {
			return nil, err
		}

		var target struct {
			URL string `json:"health_url"`
		}
		if err = json.Unmarshal(def.Config, &target); err != nil {
			target.URL = ""
		}

		health, probe := d.machines.health(id, target.URL, time.Now())
		rows = append(rows, map[string]any{"id": id, "health": health, "probe": probe, "containers": m.Containers, "owner": m.Owner, "environment": g.Environment, "logs": g.Logs, "diagnostics": g.Diagnostics, sourceField: developerSDK, "metadata": g.Metadata, "propose": g.Propose, "inventory": freshness(m), "observed_at": m.ObservedAt})
	}

	c.event.Count = len(rows)

	return rows, nil
}

func matchesReport(m Manifest, r Requirement, row store.Change) bool {
	return m.Environment == row.Environment && r.Classification == row.Classification && r.Phase == row.Phase && freshness(m) == inventoryCurrent && r.Present != nil
}

const (
	rolledBackState = "rolled_back"
	updateOperation = "update"
)

const appliedState = "applied"
