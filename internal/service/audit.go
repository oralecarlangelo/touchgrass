package service

import (
	"context"
	"fmt"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// Audit records and lists append-only action entries.
type Audit struct {
	services *store.ServiceStore
	audits   *store.AuditStore
}

// NewAudit builds an Audit service.
func NewAudit(services *store.ServiceStore, audits *store.AuditStore) *Audit {
	return &Audit{services: services, audits: audits}
}

// Record validates and stores one audit entry.
func (a *Audit) Record(ctx context.Context, record model.AuditRecord) (int64, error) {
	if record.ServiceID != "" {
		if _, err := a.services.Get(ctx, record.ServiceID); err != nil {
			return 0, err
		}
	}

	switch record.Action {
	case model.AuditProfile, model.AuditStorageAction, model.AuditImageAction, model.AuditCutover,
		model.AuditSelfUpdate,
		model.AuditRollback,
		model.AuditLogin,
		model.AuditDeploy,
		model.AuditServiceCreate,
		model.AuditServiceUpdate,
		model.AuditServiceDelete,
		model.AuditUserCreate,
		model.AuditUserUpdate,
		model.AuditUserDelete,
		model.AuditContainerApprove,
		model.AuditContainerIgnore,
		model.AuditSecurityAcknowledge,
		model.AuditSecurityResolve,
		model.AuditSecuritySuppress:
	case model.AuditSecurityPolicyCreate,
		model.AuditSecurityPolicyUpdate,
		model.AuditSecurityPolicyDelete:
	case model.AuditEnvStage,
		model.AuditEnvDiscard,
		model.AuditEnvImport,
		model.AuditEnvReveal,
		model.AuditEnvApply,
		model.AuditEnvApplyFailed,
		model.AuditEnvRollback:
	case model.AuditDeployRecord,
		model.AuditAlertRuleCreate,
		model.AuditAlertRuleDelete,
		model.AuditIssueRuleCreate,
		model.AuditIssueRuleDelete,
		model.AuditNotificationRead:
	default:
		return 0, fmt.Errorf(
			"%w: unsupported audit action %q",
			ErrInvalidInput,
			record.Action,
		)
	}

	switch record.Result {
	case model.AuditSuccess, model.AuditFailure:
	default:
		return 0, fmt.Errorf("%w: result %q (want success or failure)", ErrInvalidInput, record.Result)
	}

	if record.Actor == "" {
		return 0, fmt.Errorf("%w: actor is required", ErrInvalidInput)
	}

	entry := model.Audit{
		Actor:     record.Actor,
		Action:    record.Action,
		Result:    record.Result,
		Detail:    record.Detail,
		CreatedAt: time.Now(),
	}

	if record.ServiceID != "" {
		serviceID := record.ServiceID
		entry.ServiceID = &serviceID
	}

	return a.audits.Insert(ctx, entry)
}

// List returns entries newest first, optionally for one service.
func (a *Audit) List(
	ctx context.Context,
	serviceID string,
	limit int,
) ([]model.Audit, error) {
	return a.Search(ctx, serviceID, model.AuditQuery{Limit: limit})
}

// Search returns matching entries newest first. An explicit service takes
// precedence over the caller's list, and the HTTP guard authorizes that service.
func (a *Audit) Search(ctx context.Context, serviceID string, filter model.AuditQuery) ([]model.Audit, error) {
	if serviceID != "" {
		if _, err := a.services.Get(ctx, serviceID); err != nil {
			return nil, err
		}

		filter.ServiceIDs = []string{serviceID}
	}

	filter.Limit = clampLimit(filter.Limit)

	return a.audits.Search(ctx, filter)
}

// ListForServices returns the entries of the listed services newest
// first, for a caller whose scope is a list. Entries that belong to no
// service are never included.
func (a *Audit) ListForServices(
	ctx context.Context,
	serviceIDs []string,
	limit int,
) ([]model.Audit, error) {
	return a.audits.ListForServices(ctx, serviceIDs, clampLimit(limit))
}
