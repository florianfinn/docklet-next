// Source: docklet-next/issues/765
// Revision: 289d713c77785b9a06e54418fc64af4e5188f62e
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original executor-owned health wait control.

package activity

import (
	"context"
	"time"

	"errors"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"gorm.io/gorm"
)

const healthWaitSkippedCode = "deploy.health-wait-skipped"

// SkipHealthWait releases runningMu before calling the owner's state machine.
func (s *RuntimeService) SkipHealthWait(ctx context.Context, ref RuntimeRunReference) (activitytypes.RuntimeHealthSkip, error) {
	refused := func(reason string) activitytypes.RuntimeHealthSkip {
		return activitytypes.RuntimeHealthSkip{Result: "refused", Reason: reason}
	}
	if err := s.checkInternal(); err != nil {
		return refused("finished"), err
	}
	var row *RuntimeReceipt
	err := s.transactionInternal(ctx, func(tx *gorm.DB, _ time.Time) error {
		var err error
		row, err = runtimeReferenceRowTxInternal(tx, ref)
		return err
	})
	if err != nil {
		return refused("finished"), err
	}
	if row.OperationID == nil || (*row.OperationID != string(RuntimeDeployProject) && *row.OperationID != string(RuntimeRedeployProject)) {
		return refused("unsupported-run"), nil
	}
	if ref.Store.EnvironmentID != "0" {
		if s.remote == nil {
			return refused("unsupported-agent"), nil
		}
		return s.remote.SkipHealthWait(ctx, ref)
	}
	s.activity.runningMu.Lock()
	owner := s.owners[ref.RunID]
	var request func() string
	if owner != nil && owner.healthWait != nil {
		request = owner.healthWait.Request
	}
	s.activity.runningMu.Unlock()
	if request != nil {
		reason := request()
		if reason != "accepted" {
			return refused(reason), nil
		}
		// Diagnostic only: this audit never authorizes or replaces settlement.
		s.recordHealthWaitSkipAudit(owner.ctx, ref.RunID)
		return activitytypes.RuntimeHealthSkip{Result: "accepted"}, nil
	}
	if owner != nil {
		return refused("not-waiting"), nil
	}
	var count int64
	err = s.activity.db.WithContext(ctx).Model(&ActivityMessage{}).Where("activity_id = ? AND code = ?", ref.RunID, healthWaitSkippedCode).Count(&count).Error
	if err == nil && row.ExecutorState != nil && *row.ExecutorState == "success" && count > 0 {
		return activitytypes.RuntimeHealthSkip{Result: "accepted"}, nil
	}
	return refused("finished"), err
}

func (s *RuntimeService) recordHealthWaitSkipAudit(ctx context.Context, runID string) {
	_, _ = s.activity.AppendMessages(ctx, runID, []AppendActivityMessageRequest{{Level: "info", Code: "runtime.health-wait-skip-accepted", Message: "Runtime health wait skip accepted"}})
}

// SkipHealthWait checks the complete receipt identity without creating a refusal fence.
func (r *RuntimeReceiver) SkipHealthWait(ctx context.Context, wire activitytypes.RuntimeRunIdentity) (activitytypes.RuntimeHealthSkip, error) {
	r.binding.RLock()
	defer r.binding.RUnlock()
	refused := activitytypes.RuntimeHealthSkip{Result: "refused", Reason: "not-waiting"}
	id, err := r.identityInternal(wire)
	if err != nil {
		return refused, err
	}
	found := false
	err = r.service.transactionInternal(ctx, func(tx *gorm.DB, _ time.Time) error {
		row, err := runtimeReadTxInternal(tx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		found = row.Kind != "not_received" && row.ExecutorState != nil && *row.ExecutorState != "pending"
		return nil
	})
	if err != nil || !found {
		return refused, err
	}
	return r.service.SkipHealthWait(ctx, RuntimeRunReference{Store: r.store, RunID: wire.RunID})
}

// SkipHealthWait is a one-shot control; no durable intent is retained or replayed.
func (c *RuntimeRemoteCoordinator) SkipHealthWait(ctx context.Context, ref RuntimeRunReference) (activitytypes.RuntimeHealthSkip, error) {
	refused := activitytypes.RuntimeHealthSkip{Result: "refused", Reason: "unsupported-agent"}
	var wire activitytypes.RuntimeRunIdentity
	err := c.service.transactionInternal(ctx, func(tx *gorm.DB, _ time.Time) error {
		row, err := runtimeReferenceRowTxInternal(tx, ref)
		if err == nil {
			wire = runtimeWireIdentityInternal(row)
		}
		return err
	})
	if err != nil {
		return refused, err
	}
	transport, err := c.transport(ctx, ref.Store)
	if errors.Is(err, remenv.ErrAgentUpdateRequired) {
		return refused, nil
	}
	if err != nil {
		return refused, err
	}
	control, ok := transport.(interface {
		SkipHealthWait(context.Context, activitytypes.RuntimeRunIdentity) (activitytypes.RuntimeHealthSkip, error)
	})
	if !ok {
		return refused, nil
	}
	return control.SkipHealthWait(ctx, wire)
}
