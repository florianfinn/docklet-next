// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 proof that the stack check emits explicit per-service preparation events.

package updater

import (
	"sync"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity/preparation"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

type recordedEvents struct {
	mu     sync.Mutex
	events []string
}

func (r *recordedEvents) Seed([]string) {}
func (r *recordedEvents) Report(service, state string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, service+":"+state)
}

// The real stack check reports checking before and the outcome after each service.
func TestCheckProjectUpdatesReportsEachService(t *testing.T) {
	node := newPolicyFixture(t)
	newObservationServices(t, node)
	events := &recordedEvents{}
	_, err := node.s.CheckProjectUpdates(preparation.WithReporter(t.Context(), events), acceptanceProjectID)
	require.NoError(t, err)
	require.Equal(t, []string{"app:" + dto.PreparationChecking, "app:" + dto.PreparationCurrent}, events.events)
}

// Only the service's own check error marks it failed.
func TestPreparationStateFromCheckRecord(t *testing.T) {
	require.Equal(t, dto.PreparationFailed, preparationStateInternal(imageupdate.ImageUpdateRecord{LastError: new("registry unavailable"), HasUpdate: true}))
	require.Equal(t, dto.PreparationUpdate, preparationStateInternal(imageupdate.ImageUpdateRecord{HasUpdate: true}))
	require.Equal(t, dto.PreparationCurrent, preparationStateInternal(imageupdate.ImageUpdateRecord{UpdateType: imageupdate.UpdateTypeLocal}))
}
