// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 test access to agent preparation records and the hub forwarding port.

package activity

import (
	"context"

	"github.com/florianfinn/docklet-next/backend/internal/activity/preparation"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	updaterDTO "github.com/florianfinn/docklet-next/types/updater"
)

// BeginPreparationForTest registers an agent record exactly like a keyed Resolve.
func (r *RuntimeReceiver) BeginPreparationForTest(ctx context.Context, key string, identity activitytypes.RuntimeExecutorIdentity, target string) *preparation.Handle {
	_, handle := r.beginPreparationInternal(ctx, activitytypes.RuntimeTargetRequest{PreparationKey: key, Registration: identity}, target)
	return handle
}

// ReadRemotePreparationForTest calls the production forwarding port of the hub.
func (h *RuntimeHTTPService) ReadRemotePreparationForTest(ctx context.Context, environmentID string, identity activitytypes.RuntimeExecutorIdentity, target, key string) (updaterDTO.UpdatePreparation, error) {
	return h.ports.ReadPreparation(ctx, environmentID, identity, target, key)
}
