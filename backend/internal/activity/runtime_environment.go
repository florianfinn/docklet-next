// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-20
// License: Apache-2.0
// Deviations: Atomic production environment removal and runtime exclusion; M64 release of unsettled runs on removal.

package activity

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	environmenttypes "github.com/florianfinn/docklet-next/types/environment"
	"gorm.io/gorm"
)

// RemoveEnvironment never consults an offline executor. Every held registration
// for the environment must already have a durable disposition before deletion.
func (s *RuntimeService) RemoveEnvironment(ctx context.Context, environment string, remove func(*gorm.DB) error) error {
	return s.RemoveEnvironmentReleasing(ctx, environment, nil, remove)
}

// runtimeRemovalReason is the fixed disposition reason of runs released by a host removal.
const runtimeRemovalReason = "environment-removal"

// runtimeRemovalProbeWait bounds the refresh of executing runs: the first
// reconcile attempt has a 5 s budget and records transport-unknown right after.
const runtimeRemovalProbeWait = 6 * time.Second

var errRuntimeRemovalChanged = errors.New("unsettled runs changed before removal")

// RemoveEnvironmentReleasing refuses removal with EnvironmentRemovalBlocked while
// unsettled receipts exist. release must equal the current unsettled set, all
// releasable; those runs are released and the host removed in one transaction.
func (s *RuntimeService) RemoveEnvironmentReleasing(ctx context.Context, environment string, release []string, remove func(*gorm.DB) error) error {
	if err := s.checkInternal(); err != nil {
		return err
	}
	if environment == "0" || environment == "" || remove == nil || len(release) > 64 {
		return errRuntimeInvalidInternal
	}
	if len(release) == 0 {
		err := s.removeEnvironmentInternal(ctx, environment, nil, "", remove)
		if errors.Is(err, errRuntimeRemovalChanged) {
			return s.removalBlockedInternal(ctx, environment)
		}
		return err
	}
	ps, _ := middleware.PermissionsFromContext(ctx)
	actor, ok := user.CurrentUserFromContext(ctx)
	if !ok || actor == nil || !ps.IsGlobalAdmin() || !runtimeTextInternal(actor.ID, 256) {
		return common.NewAPIError("Releasing runs requires global administration", common.APIErrorCodeForbidden, 403)
	}
	ids := map[string]bool{}
	for _, id := range release {
		if canonical, err := runtimeUUIDInternal(id); err != nil || canonical != id || ids[id] {
			return common.NewAPIError("Invalid run list", common.APIErrorCodeValidationError, 400)
		}
		ids[id] = true
	}
	if s.remote == nil {
		return ErrRuntimeNotReady
	}
	runs := slices.Sorted(maps.Keys(ids))
	done, err := s.remote.beginRecoveryInternal(ctx, runs)
	if errors.Is(err, ErrRuntimeRecoveryInProgress) {
		return common.NewAPIError("Runtime recovery in progress", common.APIErrorCode(activitytypes.CodeRunBusy), 409)
	} else if err != nil {
		return err
	}
	err = s.removeEnvironmentInternal(ctx, environment, runs, actor.ID, remove)
	done()
	if errors.Is(err, errRuntimeRemovalChanged) {
		return s.removalBlockedInternal(ctx, environment)
	}
	return err
}

func (s *RuntimeService) removeEnvironmentInternal(ctx context.Context, environment string, release []string, actor string, remove func(*gorm.DB) error) error {
	s.activity.runningMu.Lock()
	defer s.activity.runningMu.Unlock()
	if s.localExecution == nil {
		return errRuntimeInvalidInternal
	}
	// Publish locks are striped: two runs may share one mutex.
	locked := map[*sync.Mutex]bool{}
	for _, id := range release {
		if lock := s.activity.publishLockInternal(id); !locked[lock] {
			locked[lock] = true
			lock.Lock()
			defer lock.Unlock()
		}
	}
	var released []activitytypes.RuntimeSnapshot
	var finals []*ActivityMessage
	err := s.transactionInternal(ctx, func(tx *gorm.DB, now time.Time) error {
		released, finals = nil, nil
		if s.intakePaused || s.storagePaused {
			return ErrRuntimeNotReady
		}
		local := s.localExecution.Store
		store := RuntimeStoreBinding{EnvironmentID: environment, RegistrationID: environment, ManagerID: local.ManagerID, StoreGeneration: local.StoreGeneration, ExecutorGeneration: "unregistered"}
		if err := runtimeCheckStoreTxInternal(tx, runtimeIdentityInternal{StoreGeneration: store.StoreGeneration, ManagerID: store.ManagerID, RegistrationID: store.RegistrationID, EnvironmentID: environment, ExecutorGeneration: store.ExecutorGeneration, RequestDigest: "removal"}); err != nil {
			return err
		}
		var held []RuntimeReceipt
		if err := tx.Where("environment_id = ? AND kind = 'receipt' AND settled_at IS NULL", environment).Order("run_id").Find(&held).Error; err != nil {
			return err
		}
		if len(held) != len(release) {
			return errRuntimeRemovalChanged
		}
		for i := range held {
			if held[i].RunID != release[i] {
				return errRuntimeRemovalChanged
			}
			if releasable, err := s.releasableTxInternal(tx, &held[i]); err != nil {
				return err
			} else if !releasable {
				return errRuntimeRemovalChanged
			}
			snapshot, final, err := runtimeHubDispositionTxInternal(tx, now, &held[i], runtimeDispositionInternal{Disposition: "released", By: actor, Reason: runtimeRemovalReason, ReleaseAcknowledged: true})
			if err != nil {
				return err
			}
			released, finals = append(released, snapshot), append(finals, final)
		}
		var rows []RuntimeReceipt
		if err := tx.Where("environment_id = ? AND kind = 'receipt'", environment).Find(&rows).Error; err != nil {
			return err
		}
		stores := map[string]RuntimeStoreBinding{environment: store}
		for i := range rows {
			stores[rows[i].RegistrationID] = runtimeStoreFromRowInternal(&rows[i])
		}
		for _, binding := range stores {
			var existing RuntimeRemovedTarget
			err := tx.First(&existing, "registration_id = ?", binding.RegistrationID).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if err := runtimeReceiverCreateTxInternal(tx, &RuntimeRemovedTarget{RegistrationID: binding.RegistrationID, ManagerID: binding.ManagerID, EnvironmentID: environment, StoreGeneration: local.StoreGeneration, ExecutorGeneration: binding.ExecutorGeneration, RemovedAt: now}); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
		if err := tx.Model(&RuntimeReceipt{}).Where("environment_id = ? AND final_write_at < ?", environment, now).UpdateColumn("final_write_at", now).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM container_origin_overrides WHERE registration_id=?", environment).Error; err != nil {
			return err
		}
		return remove(tx)
	})
	if err != nil {
		return err
	}
	for i, snapshot := range released {
		if finals[i] != nil {
			s.activity.publishMessageInternal(snapshot.EnvironmentID, snapshot.Type, activityMessageToDTOInternal(finals[i]))
			s.activity.publishActivityInternal(snapshot.Activity)
		}
	}
	return nil
}

// removalBlockedInternal refreshes accepted or executing runs once, then lists
// every unsettled receipt. A run whose executor did not answer is transport-unknown.
func (s *RuntimeService) removalBlockedInternal(ctx context.Context, environment string) error {
	rows, err := s.unsettledInternal(ctx, environment)
	if err != nil {
		return err
	}
	if c := s.remote; c != nil {
		var tasks []*runtimeRemoteTaskInternal
		for i := range rows {
			if *rows[i].DispatchState != "pending" && (*rows[i].ExecutorState == "accepted" || *rows[i].ExecutorState == "executing") {
				// A refused refresh (recovery in progress, paused) keeps the stored state: running blocks.
				if _, task, err := c.prepareRefreshInternal(ctx, RuntimeRunReference{Store: runtimeStoreFromRowInternal(&rows[i]), RunID: rows[i].RunID}, true, false, false); err == nil && task != nil {
					tasks = append(tasks, task)
				}
			}
		}
		if len(tasks) > 0 {
			deadline := time.NewTimer(runtimeRemovalProbeWait)
			defer deadline.Stop()
		wait:
			for _, task := range tasks {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-deadline.C:
					break wait
				case <-task.done:
				}
			}
			if rows, err = s.unsettledInternal(ctx, environment); err != nil {
				return err
			}
		}
	}
	blocked := &environmenttypes.EnvironmentRemovalBlocked{Code: environmenttypes.CodeEnvironmentRunsUnsettled, Status: 409, Runs: []environmenttypes.EnvironmentRemovalRun{}}
	s.activity.runningMu.Lock()
	defer s.activity.runningMu.Unlock()
	err = s.transactionInternal(ctx, func(tx *gorm.DB, _ time.Time) error {
		for i := range rows {
			row := &rows[i]
			run := environmenttypes.EnvironmentRemovalRun{RunID: row.RunID, State: "running"}
			kind, _ := runtimeActivityTypeInternal(*row.OperationID, *row.TargetKind)
			run.Type, run.Target = string(kind), *row.TargetID
			if row.TargetName != nil && *row.TargetName != "" {
				run.Target = *row.TargetName
			}
			releasable, err := s.releasableTxInternal(tx, row)
			if err != nil {
				return err
			}
			switch {
			case *row.DispatchState == "pending":
				run.State = "dispatching"
			case releasable:
				run.State, run.Releasable = "outcome-unknown", true
			}
			if !run.Releasable {
				blocked.Code = string(activitytypes.CodeRunBusy)
			}
			blocked.Runs = append(blocked.Runs, run)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return blocked
}

func (s *RuntimeService) unsettledInternal(ctx context.Context, environment string) ([]RuntimeReceipt, error) {
	s.activity.runningMu.Lock()
	defer s.activity.runningMu.Unlock()
	var rows []RuntimeReceipt
	err := s.transactionInternal(ctx, func(tx *gorm.DB, _ time.Time) error {
		return tx.Where("environment_id = ? AND kind = 'receipt' AND settled_at IS NULL", environment).Order("run_id").Find(&rows).Error
	})
	return rows, err
}

// Removal is durable even after its Environment row disappeared. Check before
// fresh metadata so a new key cannot hide the required 410 behind a read error.
func (s *RuntimeService) refuseRemovedEnvironmentInternal(ctx context.Context, environment string) error {
	if err := s.checkInternal(); err != nil {
		return err
	}
	if environment == "0" {
		return nil
	}
	var count int64
	if err := s.activity.db.WithContext(ctx).Model(&RuntimeRemovedTarget{}).Where("environment_id = ?", environment).Count(&count).Error; err != nil {
		return &RuntimeStoreError{Cause: err}
	}
	if count != 0 {
		return ErrRuntimeTargetRemoved
	}
	return nil
}
