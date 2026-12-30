package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Grant contains delegations and lifecycle metadata only.
type Grant struct {
	ID          string
	Previous    string
	Label       string
	Environment string
	Subject     string
	SubjectID   int64
	Issuer      string
	IssuerID    int64
	Services    []string
	Logs        bool
	Diagnostics bool
	Metadata    bool
	Propose     bool
	Created     int64
	Expires     int64
	Revoked     int64
	LastUsed    int64
}

// Change is a names-only configuration request.
type Change struct {
	AppliedRevision string
	AppliedAt       int64
	ID              string
	Subject         string
	SubjectID       int64
	Service         string
	Environment     string
	Name            string
	Classification  string
	Phase           string
	Revision        string
	Reason          string
	Operation       string
	Created         int64
	State           string
	Reviewer        int64
	Evidence        string
}

// AccessEvent records the outcome without credential or log content.
type AccessEvent struct {
	At      int64
	Actor   string
	GrantID string
	Action  string
	Target  string
	Result  string
	Count   int
	After   string
	Before  string
	Request string
}

// DeveloperStore owns developer grants, change requests and their history.
type DeveloperStore struct{ db *DB }

// NewDeveloperStore creates a repository.
func NewDeveloperStore(db *DB) *DeveloperStore { return &DeveloperStore{db: db} }

var errInactiveGrant = errors.New("inactive developer grant")

// Save optionally invalidates a predecessor in the same transaction.
func (s *DeveloperStore) Save(ctx context.Context, g Grant, hash string) error {
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}

	tx, err := s.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback() }()

	if g.Previous != "" {
		if err = revokeDeveloper(ctx, tx, g.Previous); err != nil {
			return err
		}
	}

	_, err = tx.ExecContext(ctx, "INSERT INTO developer_grants(id,verifier,spec,expires) VALUES(?,?,?,?)", g.ID, hash, string(data), g.Expires)
	if err != nil {
		return err
	}

	return tx.Commit()
}

type grantWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func revokeDeveloper(ctx context.Context, w grantWriter, id string) error {
	result, err := w.ExecContext(ctx, "UPDATE developer_grants SET revoked=unixepoch() WHERE id=? AND revoked=0", id)
	if err != nil {
		return err
	}

	return changedOne(result)
}

func changedOne(result sql.Result) error {
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if n != 1 {
		return errInactiveGrant
	}

	return nil
}

// Revoke immediately denies future requests.
func (s *DeveloperStore) Revoke(ctx context.Context, id string) error {
	return revokeDeveloper(ctx, s.db.sql, id)
}

// Lookup charges at most 60 calls per grant per minute across restarts.
func (s *DeveloperStore) Lookup(ctx context.Context, hash string) (Grant, error) {
	row := s.db.sql.QueryRowContext(ctx, `UPDATE developer_grants SET last_used=unixepoch(),
 calls=CASE WHEN window=unixepoch()/60 THEN calls+1 ELSE 1 END,window=unixepoch()/60
 WHERE verifier=? AND revoked=0 AND expires>unixepoch() AND (window<>unixepoch()/60 OR calls<60)
 RETURNING spec,revoked,last_used`, hash)

	return scanGrant(row)
}

func scanGrant(row scanner) (Grant, error) {
	var (
		g             Grant
		data          string
		revoked, used int64
	)
	if err := row.Scan(&data, &revoked, &used); err != nil {
		return g, err
	}

	err := json.Unmarshal([]byte(data), &g)
	g.Revoked, g.LastUsed = revoked, used

	return g, err
}

// Grants returns recent management metadata.
func (s *DeveloperStore) Grants(ctx context.Context) ([]Grant, error) {
	return queryRows(ctx, s.db.read, rowQuery[Grant]{what: "developer grants", query: "SELECT spec,revoked,last_used FROM developer_grants ORDER BY revoked=0 AND expires>unixepoch() DESC,rowid DESC", scan: scanGrant})
}

// Record stores the latest audit event and expires history after 30 days.
func (s *DeveloperStore) Record(ctx context.Context, event AccessEvent) error {
	event.At = time.Now().Unix()

	data, err := json.Marshal(event)
	if err != nil {
		return err
	}

	_, err = s.db.sql.ExecContext(ctx, "INSERT INTO developer_history(ts,entry) VALUES(?,?)", event.At, string(data))
	if err != nil {
		return err
	}

	_, err = s.db.sql.ExecContext(ctx, "DELETE FROM developer_history WHERE ts<?", event.At-30*86400)

	return err
}

// History lists the last 100 actions.
func (s *DeveloperStore) History(ctx context.Context) ([]AccessEvent, error) {
	return queryRows(ctx, s.db.read, rowQuery[AccessEvent]{what: "developer history", query: "SELECT entry FROM developer_history WHERE ts>=unixepoch()-2592000 ORDER BY id DESC LIMIT 100", scan: func(r scanner) (AccessEvent, error) {
		var (
			e    AccessEvent
			data string
		)
		if err := r.Scan(&data); err != nil {
			return e, err
		}

		err := json.Unmarshal([]byte(data), &e)

		return e, err
	}})
}

const changeColumns = "SELECT spec,state,reviewer,evidence FROM developer_changes "

func scanChange(r scanner) (Change, error) {
	var (
		c                     Change
		data, state, evidence string
		reviewer              int64
	)
	if err := r.Scan(&data, &state, &reviewer, &evidence); err != nil {
		return c, err
	}

	err := json.Unmarshal([]byte(data), &c)
	c.State, c.Reviewer, c.Evidence = state, reviewer, evidence

	return c, err
}

// Propose returns the original request on retries.
func (s *DeveloperStore) Propose(ctx context.Context, c Change, key string) (Change, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return Change{}, err
	}

	_, err = s.db.sql.ExecContext(ctx, `INSERT INTO developer_changes(id,subject_id,request_key,spec,state)
 VALUES(?,?,?,?,'requested') ON CONFLICT(subject_id,request_key) DO NOTHING`, c.ID, c.SubjectID, key, string(data))
	if err != nil {
		return Change{}, err
	}

	return scanChange(s.db.read.QueryRowContext(ctx, changeColumns+"WHERE subject_id=? AND request_key=?", c.SubjectID, key))
}

// Change looks up a single request.
func (s *DeveloperStore) Change(ctx context.Context, id string) (Change, error) {
	return scanChange(s.db.read.QueryRowContext(ctx, changeColumns+"WHERE id=?", id))
}

// Changes lists outstanding requests first.
func (s *DeveloperStore) Changes(ctx context.Context) ([]Change, error) {
	return queryRows(ctx, s.db.read, rowQuery[Change]{what: "developer changes", query: changeColumns + "ORDER BY state IN ('requested','reviewed','applied') DESC,rowid DESC LIMIT 200", scan: scanChange})
}

// Transition prevents concurrent reviews from overriding each other.
func (s *DeveloperStore) Transition(ctx context.Context, c Change, next string) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}

	result, err := s.db.sql.ExecContext(ctx, `UPDATE developer_changes SET state=?,reviewer=?,evidence=?,spec=? WHERE id=? AND state=?`, next, c.Reviewer, c.Evidence, string(data), c.ID, c.State)
	if err != nil {
		return err
	}

	return changedOne(result)
}

// Installation returns the database identity used to detect misrouted tunnels.
func (s *DeveloperStore) Installation(ctx context.Context) (string, error) {
	var id string

	err := s.db.read.QueryRowContext(ctx, "SELECT installation FROM developer_installation WHERE singleton=1").Scan(&id)

	return id, err
}
