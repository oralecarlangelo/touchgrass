package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// ResourceDecision describes one evaluated window. Missing data is not a
// healthy decision and should not be submitted.
type ResourceDecision struct {
	Sample                model.ResourceSample
	Signal, Title, Detail string
	Breach                bool
}

// RecordResources atomically records inbox events and their cooldowns.
func (s *NotificationStore) RecordResources(ctx context.Context, decisions []ResourceDecision) error {
	if len(decisions) == 0 {
		return nil
	}

	tx, err := s.db.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting resource findings: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, d := range decisions {
		if err := recordResource(ctx, tx, d); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing resource notifications: %w", err)
	}

	return nil
}

func recordResource(ctx context.Context, tx *sql.Tx, d ResourceDecision) error {
	sample := d.Sample
	if strings.HasPrefix(sample.ID, "host:") && sample.ServiceID != "" {
		return nil
	}

	const lookup = `SELECT t.key,COALESCE(f.last_breach,0),COALESCE(f.last_notice,0),COALESCE(f.cleared,-1)
 FROM resource_targets t LEFT JOIN resource_findings f ON f.owner=t.key AND f.signal=?
 WHERE t.target=? AND t.generation=? AND t.service=? AND t.last_seen=?
 AND (t.service='' OR EXISTS(SELECT 1 FROM services WHERE id=t.service))`

	var state resourceState

	minute := sample.At.Unix() / 60

	err := tx.QueryRowContext(ctx, lookup, d.Signal, sample.ID, sample.Generation, sample.ServiceID, minute).
		Scan(&state.owner, &state.last, &state.notice, &state.cleared)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("reading resource latch: %w", err)
	}

	return state.record(ctx, tx, d)
}

type resourceState struct{ owner, last, notice, cleared int64 }

func (state resourceState) record(ctx context.Context, tx *sql.Tx, d ResourceDecision) error {
	sample := d.Sample
	minute := sample.At.Unix() / 60

	last, notice, cleared := state.last, state.notice, state.cleared
	if minute <= last {
		return nil
	}
	// cleared=0 means active, a positive value is the first healthy minute,
	// and -1 means recovered. Never turn stale or duplicate samples into recovery.
	send := false

	switch {
	case d.Breach:
		if minute-notice >= 30 {
			notice = minute
			send = true
		}

		if !send && cleared < 0 {
			return nil
		}

		last, cleared = minute, 0
	case cleared < 0 || minute <= cleared:
		return nil
	case cleared == minute-1:
		cleared, send = -1, true
		d.Title = "Recovered: " + d.Title
	default:
		cleared = minute
	}

	if send {
		body := d.Detail + "\nTarget: " + sample.ID

		_, err := tx.ExecContext(ctx, `INSERT INTO notifications(service_id,kind,title,body,created_at)
   VALUES(?,'resource',?,?,?)`, nullString(sample.ServiceID), d.Title+" · "+sample.Name, body, formatTime(sample.At))
		if err != nil {
			return fmt.Errorf("recording resource notification: %w", err)
		}
	}

	_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO resource_findings VALUES(?,?,?,?,?)",
		state.owner, d.Signal, last, notice, cleared)
	if err != nil {
		return fmt.Errorf("updating resource latch: %w", err)
	}

	return nil
}
