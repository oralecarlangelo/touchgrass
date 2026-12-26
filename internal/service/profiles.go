package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/authz"
	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

const (
	profileRunning   = "running"
	profileCancelled = "cancelled"
	profileFailed    = "failed"
	profileComplete  = "complete"
	profileUnsafe    = "capture blocked by host pressure, recent activity or unavailable safety data"
)

// Profile contains sanitized frames only. No raw event stream reaches storage.
type Profile struct {
	ID         string               `json:"id"`
	Generation string               `json:"generation"`
	StartedAt  time.Time            `json:"started_at"`
	State      string               `json:"state"`
	Reason     string               `json:"reason"`
	Stacks     []model.ProfileStack `json:"stacks"`
}

type captureJob struct {
	target, actor, leader string
	userID                int64
	stop                  chan struct{}
	result                Profile
}

func (d *Diagnostics) cooling() bool {
	return len(d.history) > 0 && time.Since(d.history[len(d.history)-1].result.StartedAt) < 5*time.Minute
}

// Readiness returns a safe operator-facing explanation. Actual safety checks run at capture time.
func (d *Diagnostics) Readiness(ctx context.Context, id, generation string) string {
	if !d.Enabled() || !d.cfg.Settings.Capture {
		return "CPU profiling is disabled."
	}

	d.mu.Lock()
	busy := d.cooling()
	d.mu.Unlock()

	if busy {
		return "A capture is running or the host is in its five-minute cooldown."
	}

	if !d.live(ctx, id, generation) {
		return "No current sample for this target."
	}

	if d.ready(ctx, id) != nil {
		return "The local profiler or sampling permissions are unavailable."
	}

	return ""
}

// StartProfile schedules at most one job. The caller cannot choose a command, PID, rate or duration.
func (d *Diagnostics) StartProfile(ctx context.Context, id, generation, actor string) (Profile, error) {
	if reason := d.Readiness(ctx, id, generation); reason != "" {
		return Profile{}, errors.New(reason)
	}

	userID := d.operator(ctx, actor)

	leader, err := d.leader(id)
	if err != nil || userID == 0 || !d.safe(ctx) {
		return Profile{}, errors.New(profileUnsafe)
	}

	job := &captureJob{userID: userID, leader: leader, target: id, actor: actor, stop: make(chan struct{}), result: Profile{
		ID: rand.Text(), Generation: generation, StartedAt: time.Now().UTC(), State: profileRunning, Stacks: []model.ProfileStack{},
	}}

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.cooling() {
		return Profile{}, errors.New("another capture started")
	}

	if !d.record(ctx, job, actor, "request") {
		return Profile{}, errors.New("capture audit unavailable")
	}

	select {
	case d.jobs <- job:
		d.expire()

		if len(d.history) >= 5 {
			d.history[0] = nil
			d.history = d.history[1:]
		}

		d.history = append(d.history, job)

		return job.result, nil
	default:
		return Profile{}, errors.New("capture worker busy")
	}
}

// CancelProfile must match both the full target and the opaque job ID.
func (d *Diagnostics) CancelProfile(ctx context.Context, target, id, actor string) bool {
	if !d.Enabled() {
		return false
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	for _, j := range d.history {
		if j.target == target && j.result.ID == id && j.result.State == profileRunning {
			close(j.stop)
			j.result.State = profileCancelled
			d.record(ctx, j, actor, profileCancelled)

			return true
		}
	}

	return false
}

func (d *Diagnostics) record(ctx context.Context, j *captureJob, actor, state string) bool {
	result := model.AuditSuccess
	if state == profileFailed {
		result = model.AuditFailure
	}

	_, err := d.cfg.Audit.Record(ctx, model.AuditRecord{
		Actor: actor, Action: model.AuditProfile, Result: result,
		Detail: state + " " + j.target + " " + j.result.ID,
	})
	if err != nil {
		d.cfg.Logger.Warn("profile audit failed", "error", err)
	}

	return err == nil
}

func (d *Diagnostics) worker(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.mu.Lock()
			d.expire()
			d.mu.Unlock()
		case job := <-d.jobs:
			stacks, reason := d.execute(ctx, job)
			d.finish(ctx, job, stacks, reason)
		}
	}
}

func (d *Diagnostics) finish(ctx context.Context, j *captureJob, stacks []model.ProfileStack, reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if j.result.State == profileCancelled {
		return
	}

	if reason != "" {
		j.result.State = profileFailed
		j.result.Reason = reason
	} else {
		j.result.State = profileComplete
		j.result.Stacks = stacks
	}

	d.record(ctx, j, j.actor, j.result.State)
}

func (d *Diagnostics) execute(parent context.Context, j *captureJob) ([]model.ProfileStack, string) {
	ctx, cancel := context.WithTimeout(parent, 23*time.Second)
	defer cancel()

	previous, ok := d.cpu()
	if !ok || !d.safe(ctx) {
		return nil, profileUnsafe
	}

	select {
	case <-j.stop:
		return nil, profileCancelled
	case <-ctx.Done():
		return nil, profileUnsafe
	case <-time.After(500 * time.Millisecond):
	}

	if !d.pressureOK(&previous) || !d.sameTarget(ctx, j) {
		return nil, profileUnsafe
	}

	result := make(chan []model.ProfileStack, 1)
	go func() {
		rows, err := d.capture(ctx, j.target, j.result.Generation)
		if err != nil {
			rows = nil
		}

		result <- rows
	}()

	return d.awaitCapture(ctx, j, previous, result)
}

func (d *Diagnostics) sameTarget(ctx context.Context, j *captureJob) bool {
	leader, err := d.leader(j.target)
	return err == nil && leader == j.leader && d.operator(ctx, j.actor) == j.userID && d.live(ctx, j.target, j.result.Generation)
}

func (d *Diagnostics) awaitCapture(ctx context.Context, j *captureJob, previous cpuSample, result <-chan []model.ProfileStack) ([]model.ProfileStack, string) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, profileUnsafe
		case <-j.stop:
			return nil, profileCancelled
		case <-ticker.C:
			if !d.pressureOK(&previous) || !d.safe(ctx) || !d.sameTarget(ctx, j) {
				return nil, profileUnsafe
			}
		case rows := <-result:
			if !d.sameTarget(ctx, j) || !d.safe(ctx) {
				return nil, profileUnsafe
			}

			return checkedStacks(rows)
		}
	}
}

func checkedStacks(rows []model.ProfileStack) ([]model.ProfileStack, string) {
	encoded, err := json.Marshal(rows)
	if len(rows) == 0 || err != nil || len(encoded) > 2<<20 {
		return nil, "No usable samples. Check helper permissions and target activity."
	}

	return rows, ""
}

func (d *Diagnostics) operator(ctx context.Context, actor string) int64 {
	user, err := store.NewUserStore(d.cfg.DB).ByUsername(ctx, actor)
	if err != nil || user.DisabledAt != nil || user.MustChangePassword {
		return 0
	}

	subject := authz.Subject{Username: actor, Role: user.Role, AllServices: user.AllServices}
	if !subject.CanFleet(authz.HostManage) {
		return 0
	}

	return user.ID
}
