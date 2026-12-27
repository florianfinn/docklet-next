// Source: getarcaneapp/arcane/backend/internal/volume/children/backup/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed S3 backup destinations; M12 backup foundation; M12 persisted volume lifecycle and legacy restore cut.; Remove legacy archive and centralized volume execution; preserve historical metadata deletion and safety pins; notification and Auto Heal contracts and delivery for #296; M16 bind mounts and backup completion; M18 live scheduling, policy and contract foundation.

package backup

import "context"
import "github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/policies"

func (s *Service) newPolicies(deps Dependencies) *policies.Service {
	return policies.NewService(policies.Dependencies{
		DB:             deps.DB,
		Acquire:        s.acquireScheduled,
		ValidateTarget: s.validatePolicyTarget,
		Location:       deps.Location,
		ZoneProvider:   deps.ZoneProvider,
		Activity:       deps.Activity,
		AlreadyRunning: deps.AlreadyRunning,
		LatestRun:      s.latestRunInternal,
		CreateBackup:   s.scheduledBackupInternal,
		Reconcile:      s.ReconcileBackup,
	})
}

// acquireScheduled owns a scheduled backup before its activity exists. With exclusive, a run on the
// volume counts as busy, so the schedule waits without holding anything.
func (s *Service) acquireScheduled(ctx context.Context, name string, exclusive bool) (context.Context, func(), error) {
	owned, owner, err := s.acquireOperation(ctx, name, "")
	if err != nil {
		return ctx, nil, err
	}
	if exclusive && s.claimExclusive(owner, name) != nil {
		owner.Release(ctx)
		return ctx, nil, s.deps.AlreadyRunning
	}
	return owned, func() { owner.Release(ctx) }, nil
}
