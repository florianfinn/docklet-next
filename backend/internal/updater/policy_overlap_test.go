// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for scheduled updates that meet a restore.

package updater

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/pkg/scheduler/jobcontext"
	a "github.com/florianfinn/docklet-next/types/activity"
	st "github.com/florianfinn/docklet-next/types/scheduler"
	dto "github.com/florianfinn/docklet-next/types/updater"
)

func activeSnapshot(status a.Status) a.RuntimeSnapshot {
	return a.RuntimeSnapshot{Activity: a.Activity{Status: status}, RuntimeKnowledge: a.RuntimeKnowledge{OutcomeState: a.RuntimeOutcomeKnown}}
}

// The first window waits for a restore; the window of another stack on the host is due meanwhile.
func TestOverlappingUpdateWindowQueuesBehindTheActiveRun(t *testing.T) {
	f := newPolicyFixture(t)
	first, second := f.save(t, "first", "scheduled"), f.save(t, "second", "scheduled")
	window := func(ctx context.Context, id, run string) (st.Outcome, error) {
		return f.s.RunUpdateWindow(jobcontext.WithExecution(ctx, st.Run{ID: run, AttemptCount: 1}, nil), id)
	}
	var during st.Outcome
	firstRun, queued := "", false
	f.wait = func(id string) (a.RuntimeSnapshot, error) {
		done := a.RuntimeSnapshot{Activity: a.Activity{Status: a.StatusSuccess, ImageLifecycle: &dto.LifecycleResult{Verified: true}}, RuntimeKnowledge: a.RuntimeKnowledge{OutcomeState: a.RuntimeOutcomeKnown}}
		if firstRun == "" {
			firstRun = id
			f.receipts[id] = activeSnapshot(a.StatusRunning)
			var err error
			during, err = window(t.Context(), second.ID, "second-window")
			require.NoError(t, err)
			return done, nil
		}
		if id == firstRun {
			queued = true
			require.Equal(t, []string{"first"}, f.targets, "the second update starts only afterwards")
			f.receipts[id] = done
		}
		return done, nil
	}
	out, err := window(t.Context(), first.ID, "first-window")
	require.NoError(t, err)
	require.True(t, queued)
	require.Equal(t, st.Succeeded, out.Status)
	require.Equal(t, st.Succeeded, during.Status, "%+v", during)
	require.Equal(t, []string{"first", "second"}, f.targets)
}

func TestBusyVolumeSkipsTheScheduledUpdate(t *testing.T) {
	target, unknown := imagePolicySnapshotTarget("stack", "run", a.RuntimeSnapshot{
		Activity:         a.Activity{Status: a.StatusFailed, ImageLifecycle: &dto.LifecycleResult{RunID: "run", Code: "runtime.volume-busy", HTTPStatus: 409, Recovery: &dto.RecoveryResult{Outcome: "not-needed"}}},
		RuntimeKnowledge: a.RuntimeKnowledge{OutcomeState: a.RuntimeOutcomeKnown},
	})
	require.False(t, unknown)
	require.Equal(t, st.Skipped, target.Status)
	require.Equal(t, "runtime.volume-busy", target.Code)
}
