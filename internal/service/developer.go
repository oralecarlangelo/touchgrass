package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/authz"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// Developer isolates developer access from interactive console authentication.
type Developer struct {
	db         *store.DB
	machines   *Machines
	path       string
	signingKey string
	records    *store.DeveloperStore
	users      *store.UserStore
	services   *store.ServiceStore
}

// Manifest is an operator-maintained names-only inventory.
type Manifest struct {
	Containers  bool
	Environment string
	Owner       string
	Events      []string
	Routes      []string
	ErrorCodes  []string
	Revision    string
	ObservedAt  int64
	Entries     map[string]Requirement
}

// Requirement describes a declared setting, never its value.
type Requirement struct {
	Phase          string
	Classification string
	Present        *bool
}

// Management is the session-only admin command.
type Management struct {
	Label       string
	Subject     string
	Days        int
	Environment string
	Services    []string
	Logs        bool
	Diagnostics bool
	Metadata    bool
	Propose     bool
	Next        string
	Evidence    string
}

type credential struct {
	Grant store.Grant
	Token string
}

var (
	errDeveloper = errors.New("developer access denied")
	safeRoute    = regexp.MustCompile("^(unmatched|/[a-zA-Z0-9_:/.-]{0,191})$")
	safeID       = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,80}$")
	envName      = regexp.MustCompile("^[A-Z][A-Z0-9_]{0,79}$")
)

// WithReports supplies only pre-existing machine observations.
func (d *Developer) WithReports(m *Machines) *Developer {
	if d != nil {
		d.machines = m
	}

	return d
}

// NewDeveloper requires an explicit manifest path.
func NewDeveloper(db *store.DB, path string) *Developer {
	if path == "" {
		return nil
	}

	return &Developer{db: db, path: path, signingKey: rand.Text(), records: store.NewDeveloperStore(db), users: store.NewUserStore(db), services: store.NewServiceStore(db)}
}

func (d *Developer) manifests() (map[string]Manifest, error) {
	data, err := os.ReadFile(d.path)
	if err != nil {
		return nil, err
	}

	var m map[string]Manifest
	if err = json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	for id, v := range m {
		if !safeID.MatchString(id) || !safeID.MatchString(v.Environment) || !safeID.MatchString(v.Owner) || !safeID.MatchString(v.Revision) {
			return nil, errDeveloper
		}

		for _, event := range v.Events {
			if !safeID.MatchString(event) {
				return nil, errDeveloper
			}
		}

		for _, route := range v.Routes {
			if !safeRoute.MatchString(route) {
				return nil, errDeveloper
			}
		}

		for _, code := range v.ErrorCodes {
			if !safeID.MatchString(code) {
				return nil, errDeveloper
			}
		}

		for name, r := range v.Entries {
			if !envName.MatchString(name) || !validRequirement(r) {
				return nil, errDeveloper
			}
		}
	}

	return m, nil
}

func validRequirement(r Requirement) bool {
	switch r.Phase {
	case "build":
		return r.Classification == "public"
	case "runtime":
		return slices.Contains([]string{"public", "internal", "secret"}, r.Classification)
	default:
		return false
	}
}

func digest(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func (d *Developer) check(ctx context.Context, g store.Grant, m map[string]Manifest) error {
	if !d.validIssuer(ctx, g) {
		return errDeveloper
	}

	u, err := d.users.ByID(ctx, g.SubjectID)
	if err != nil || u.Disabled() || u.MustChangePassword || u.Username != g.Subject {
		return errDeveloper
	}

	subject := authz.Subject{Role: u.Role, AllServices: u.AllServices, Services: u.Services}
	for _, id := range g.Services {
		if _, err = d.services.Get(ctx, id); err != nil || m[id].Environment != g.Environment || !subject.Can(authz.ServiceRead, id) {
			return errDeveloper
		}

		if !granted(subject, id, g) || (g.Metadata && len(m[id].Entries) == 0) {
			return errDeveloper
		}
	}

	return nil
}

func (d *Developer) create(ctx context.Context, actor string, in Management) (store.Grant, error) {
	if in.Days == 0 {
		in.Days = 7
	}

	if !validGrant(in) {
		return store.Grant{}, errDeveloper
	}

	if len(in.Label) < 1 || len(in.Label) > 80 || (!in.Metadata && !in.Logs && !in.Diagnostics) || (in.Propose && !in.Metadata) {
		return store.Grant{}, errDeveloper
	}

	issuer, err := d.users.ByUsername(ctx, actor)
	if err != nil {
		return store.Grant{}, err
	}

	u, err := d.users.ByUsername(ctx, in.Subject)
	if err != nil {
		return store.Grant{}, err
	}

	return store.Grant{Issuer: actor, IssuerID: issuer.ID, Subject: u.Username, SubjectID: u.ID, Label: in.Label, Environment: in.Environment, Services: in.Services, Logs: in.Logs, Diagnostics: in.Diagnostics, Metadata: in.Metadata, Propose: in.Propose, Expires: time.Now().Add(time.Duration(in.Days) * 24 * time.Hour).Unix()}, nil
}

func (d *Developer) rotate(ctx context.Context, id string) (store.Grant, error) {
	grants, err := d.records.Grants(ctx)
	if err != nil {
		return store.Grant{}, err
	}

	for _, g := range grants {
		if g.ID == id && g.Revoked == 0 && g.Expires > time.Now().Unix() {
			g.Previous = id
			g.LastUsed = 0

			return g, nil
		}
	}

	return store.Grant{}, errDeveloper
}

func (d *Developer) issue(ctx context.Context, g store.Grant) (credential, error) {
	m, err := d.manifests()
	if err != nil || d.check(ctx, g, m) != nil {
		return credential{}, errDeveloper
	}

	g.ID = rand.Text()
	g.Created = time.Now().Unix()

	token := "tgd_" + rand.Text() + rand.Text()
	if err = d.records.Save(ctx, g, digest(token)); err != nil {
		return credential{}, err
	}

	return credential{Grant: g, Token: token}, nil
}

// Installation returns the stable identity for private operator pairing.
func (d *Developer) Installation(ctx context.Context) (string, error) {
	return d.records.Installation(ctx)
}

// Overview returns the operator queue and grant inventory.
func (d *Developer) Overview(ctx context.Context) (any, error) {
	grants, err := d.records.Grants(ctx)
	if err != nil {
		return nil, err
	}

	changes, err := d.records.Changes(ctx)
	if err != nil {
		return nil, err
	}

	history, err := d.records.History(ctx)
	if err != nil {
		return nil, err
	}

	installation, err := d.Installation(ctx)
	if err != nil {
		return nil, err
	}
	m, err := d.manifests()

	return map[string]any{"installation": installation, "grants": grants, "changes": changes, "history": history, "services": m}, err
}

// Manage accepts only fleet administrator commands.
func (d *Developer) Manage(ctx context.Context, actor, action, id string, in Management) (any, error) {
	var (
		g   store.Grant
		err error
	)

	event := store.AccessEvent{Actor: actor, Action: action, Target: id, Request: rand.Text(), Result: "attempt"}
	if !safeID.MatchString(action) || !safeID.MatchString("x"+id) {
		return nil, errDeveloper
	}

	if err = d.records.Record(ctx, event); err != nil {
		return nil, err
	}

	var out any

	switch action {
	case createAction:
		g, err = d.create(ctx, actor, in)
	case "rotate":
		g, err = d.rotate(ctx, id)
	case "revoke":
		err = d.records.Revoke(ctx, id)
	case "review":
		err = d.review(ctx, actor, id, in)
	default:
		err = errDeveloper
	}

	if err == nil && (action == createAction || action == "rotate") {
		var issued credential

		issued, err = d.issue(ctx, g)
		event.GrantID = issued.Grant.ID
		out = issued
	}

	event.Result = "ok"
	if err != nil {
		event.Result = "denied"
	}

	if auditErr := d.records.Record(ctx, event); auditErr != nil {
		return nil, fmt.Errorf("recording management action: %w", auditErr)
	}

	return out, err
}

func (d *Developer) validIssuer(ctx context.Context, g store.Grant) bool {
	issuer, err := d.users.ByID(ctx, g.IssuerID)
	return err == nil && !issuer.Disabled() && !issuer.MustChangePassword && issuer.Username == g.Issuer && authz.RoleHolds(issuer.Role, authz.DeveloperManage) && issuer.AllServices
}

func validGrant(in Management) bool {
	return in.Days >= 1 && in.Days <= 30 && len(in.Services) > 0 && len(in.Services) <= 32 && safeID.MatchString(in.Environment)
}

func granted(subject authz.Subject, id string, g store.Grant) bool {
	if g.Diagnostics && (!subject.Can(authz.MetricsRead, id) || !subject.Can(authz.DeployRead, id)) {
		return false
	}

	return (!g.Logs || subject.Can(authz.LogsRead, id)) && (!g.Metadata || subject.Can(authz.EnvReadKeys, id)) && (!g.Propose || subject.Can(authz.EnvStage, id))
}

const (
	createAction     = "create"
	developerSDK     = "sdk"
	sourceField      = "source"
	inventoryCurrent = "current"
	inventoryUnknown = "unknown"
	inventoryStale   = "stale"
	settingMissing   = "missing"
	reviewedState    = "reviewed"
)
