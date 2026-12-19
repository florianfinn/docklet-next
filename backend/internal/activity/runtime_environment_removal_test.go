// Source: docklet-next/issues/885
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 host removal that releases unsettled runs (W4).

package activity

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	environmenttypes "github.com/florianfinn/docklet-next/types/environment"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const removalEnv = "example-remote"

// removalFixture is a remote coordinator with a configured local executor, which
// environment removal requires. Followers stay idle so only the refresh queries.
func removalFixture(t *testing.T, p *remoteTransportProbe) *remoteFixtureInternal {
	t.Helper()
	f := remoteFixture(t, p, RuntimeReconcileSchedule{})
	f.control.followEvery = time.Hour
	local := f.command().Store
	require.NoError(t, f.service.ConfigureLocal(RuntimeLocalConfig{ApplicationContext: t.Context(), Store: local, Executor: b2ExecutorFunc(func(context.Context, RuntimeCommand, io.Writer) error { return nil })}))
	return f
}

// admitRemote admits one more run on the fixture's remote store for another target.
func (f *remoteFixtureInternal) admitRemote(t *testing.T) RuntimeRunReference {
	t.Helper()
	command := f.commandValue
	command.Key = uuid.NewString()
	command.Target.ID = "example-stack-" + uuid.NewString()[:8]
	result, err := f.service.Admit(t.Context(), command)
	require.NoError(t, err)
	return RuntimeRunReference{Store: command.Store, RunID: result.ActivityID}
}

// setReceipt moves a receipt into a state the producers reach (schema checks apply).
func (f *remoteFixtureInternal) setReceipt(t *testing.T, runID string, columns map[string]any) {
	t.Helper()
	require.NoError(t, f.store.svc.db.Model(&RuntimeReceipt{}).Where("run_id = ?", runID).UpdateColumns(columns).Error)
}

func (f *remoteFixtureInternal) unknown(t *testing.T, ref RuntimeRunReference, reason string) {
	t.Helper()
	f.setReceipt(t, ref.RunID, map[string]any{"dispatch_state": "dispatching", "dispatched_at": f.store.now})
	_, err := f.service.remoteUnknownInternal(t.Context(), ref, reason)
	require.NoError(t, err)
}

func removalBlocked(t *testing.T, err error) *environmenttypes.EnvironmentRemovalBlocked {
	t.Helper()
	var blocked *environmenttypes.EnvironmentRemovalBlocked
	require.ErrorAs(t, err, &blocked)
	require.Equal(t, 409, blocked.Status)
	return blocked
}

func removalStates(blocked *environmenttypes.EnvironmentRemovalBlocked) map[string]string {
	out := map[string]string{}
	for _, run := range blocked.Runs {
		state := run.State
		if run.Releasable {
			state += "/releasable"
		}
		out[run.RunID] = state
	}
	return out
}

// runningAnswer is an active executor answer for the run's own target.
func (f *remoteFixtureInternal) runningAnswer(t *testing.T, id activitytypes.RuntimeRunIdentity) activitytypes.RuntimeExecutionOutcome {
	var row RuntimeReceipt
	require.NoError(t, f.store.svc.db.First(&row, "run_id = ?", id.RunID).Error)
	answer := remoteAnswer(id, f.store.now, activitytypes.StatusRunning)
	answer.Detail.Activity.ResourceID = row.TargetID
	return answer
}

func activeAnswer(t *testing.T, f *remoteFixtureInternal) func(context.Context, activitytypes.RuntimeRunIdentity) (activitytypes.RuntimeExecutionOutcome, error) {
	return func(_ context.Context, id activitytypes.RuntimeRunIdentity) (activitytypes.RuntimeExecutionOutcome, error) {
		return f.runningAnswer(t, id), nil
	}
}

// B4.1: releasable is exactly the Release predicate; executing rows that answer are running.
func TestRuntimeRemovalClassifiesEveryUnsettledReceipt(t *testing.T) {
	p := &remoteTransportProbe{}
	f := removalFixture(t, p)
	p.query = activeAnswer(t, f)
	p.execute = func(_ context.Context, e activitytypes.RuntimeExecutionEnvelope) (activitytypes.RuntimeExecutionOutcome, error) {
		return f.runningAnswer(t, e.Identity), nil
	}
	transport, continuity, sent, accepted, executing, pending := f.ref, f.admitRemote(t), f.admitRemote(t), f.admitRemote(t), f.admitRemote(t), f.admitRemote(t)
	f.unknown(t, transport, "transport")
	f.unknown(t, continuity, "process-continuity")
	f.setReceipt(t, sent.RunID, map[string]any{"dispatch_state": "dispatching", "dispatched_at": f.store.now})
	for _, ref := range []RuntimeRunReference{accepted, executing} {
		_, err := f.control.Start(t.Context(), ref, f.commandValue.Options)
		require.NoError(t, err)
		require.NoError(t, f.control.WaitDispatch(t.Context(), ref.RunID))
	}
	f.setReceipt(t, executing.RunID, map[string]any{"executor_state": "executing", "executor_started_at": f.store.now})
	removed := false
	blocked := removalBlocked(t, f.service.RemoveEnvironment(t.Context(), removalEnv, func(*gorm.DB) error { removed = true; return nil }))
	require.False(t, removed)
	require.Equal(t, string(activitytypes.CodeRunBusy), blocked.Code)
	require.Equal(t, map[string]string{
		transport.RunID: "outcome-unknown/releasable", continuity.RunID: "outcome-unknown/releasable", sent.RunID: "outcome-unknown/releasable",
		accepted.RunID: "running", executing.RunID: "running", pending.RunID: "dispatching",
	}, removalStates(blocked))
	for _, run := range blocked.Runs {
		require.Equal(t, string(activitytypes.TypeProjectDeploy), run.Type)
		require.Equal(t, "Example stack", run.Target)
	}

	// Only releasable rows left: the refusal is confirmable.
	p.query = nil
	f.setReceipt(t, pending.RunID, map[string]any{"dispatch_state": "dispatching", "dispatched_at": f.store.now})
	blocked = removalBlocked(t, f.service.RemoveEnvironment(t.Context(), removalEnv, func(*gorm.DB) error { removed = true; return nil }))
	require.Equal(t, environmenttypes.CodeEnvironmentRunsUnsettled, blocked.Code)
	require.Len(t, blocked.Runs, 6)
	require.False(t, removed)
}

// B4.2: an executing row is probed in this request; no answer within the budget is transport-unknown.
func TestRuntimeRemovalRefreshesExecutingRuns(t *testing.T) {
	cases := map[string]struct {
		direct  bool
		answers bool
	}{"fake/unreachable": {}, "fake/executing": {answers: true}, "direct/unreachable": {direct: true}, "direct/executing": {direct: true, answers: true}}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := &remoteTransportProbe{}
			f := removalFixture(t, p)
			p.execute = func(_ context.Context, e activitytypes.RuntimeExecutionEnvelope) (activitytypes.RuntimeExecutionOutcome, error) {
				return remoteAnswer(e.Identity, f.store.now, activitytypes.StatusRunning), nil
			}
			f.start(t)
			require.Equal(t, "accepted", *f.receipt(t).ExecutorState)
			var queries atomic.Int32
			if tc.direct {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					queries.Add(1)
					if !tc.answers {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					row := f.receipt(t)
					w.Header().Set("Content-Type", "application/json")
					_ = json.MarshalWrite(w, remoteAnswer(runtimeWireIdentityInternal(&row), f.store.now, activitytypes.StatusRunning))
				}))
				defer server.Close()
				access := func(ctx context.Context, _ string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
					return ctx, func() {}, nil
				}
				sender, err := NewRuntimeSender(RuntimeRemoteTarget{EnvironmentID: removalEnv, Endpoint: server.URL, Token: uuid.NewString(), AgentContractVersion: 35}, access, server.Client(), nil)
				require.NoError(t, err)
				f.control.transport = func(context.Context, RuntimeStoreBinding) (RuntimeRemoteTransport, error) { return sender, nil }
			} else if tc.answers {
				p.query = activeAnswer(t, f)
			}
			blocked := removalBlocked(t, f.service.RemoveEnvironment(t.Context(), removalEnv, func(*gorm.DB) error { return nil }))
			require.Len(t, blocked.Runs, 1)
			if tc.answers {
				require.Equal(t, string(activitytypes.CodeRunBusy), blocked.Code)
				require.Equal(t, "running", blocked.Runs[0].State)
				require.False(t, blocked.Runs[0].Releasable)
			} else {
				require.Equal(t, environmenttypes.CodeEnvironmentRunsUnsettled, blocked.Code)
				require.Equal(t, "outcome-unknown", blocked.Runs[0].State)
				require.True(t, blocked.Runs[0].Releasable)
			}
			if tc.direct {
				require.Positive(t, queries.Load(), "the probe reached the agent over HTTP")
			} else {
				require.Positive(t, p.queries.Load())
			}
		})
	}
}

// B4.3: a new run or new evidence between the refusal and the confirmation refuses again; nothing is released.
func TestRuntimeRemovalRefusesChangedSet(t *testing.T) {
	for _, change := range []string{"new-run", "new-evidence", "subset"} {
		t.Run(change, func(t *testing.T) {
			p := &remoteTransportProbe{}
			f := removalFixture(t, p)
			f.unknown(t, f.ref, "transport")
			other := f.admitRemote(t)
			f.unknown(t, other, "transport")
			release := []string{f.ref.RunID, other.RunID}
			switch change {
			case "new-run":
				f.unknown(t, f.admitRemote(t), "transport")
			case "new-evidence":
				row := f.receipt(t)
				_, err := f.service.applyRemoteInternal(t.Context(), f.ref, f.runningAnswer(t, runtimeWireIdentityInternal(&row)), true)
				require.NoError(t, err)
				p.query = activeAnswer(t, f)
			case "subset":
				release = release[:1]
			}
			removed := false
			err := f.service.RemoveEnvironmentReleasing(remoteAdminContext(t.Context()), removalEnv, release, func(*gorm.DB) error { removed = true; return nil })
			blocked := removalBlocked(t, err)
			require.False(t, removed)
			if change == "new-evidence" {
				require.Equal(t, string(activitytypes.CodeRunBusy), blocked.Code)
			} else {
				require.Equal(t, environmenttypes.CodeEnvironmentRunsUnsettled, blocked.Code)
			}
			var released int64
			require.NoError(t, f.store.svc.db.Model(&RuntimeReceipt{}).Where("environment_id = ? AND hub_disposition IS NOT NULL", removalEnv).Count(&released).Error)
			require.Zero(t, released)
		})
	}
}

// B4.4: a removal body failing after removal-side writes keeps every run unreleased and the host.
func TestRuntimeRemovalRollsBackReleaseWithRemoval(t *testing.T) {
	p := &remoteTransportProbe{}
	f := removalFixture(t, p)
	f.unknown(t, f.ref, "transport")
	injected := errors.New("synthetic removal failure")
	wrote := false
	err := f.service.RemoveEnvironmentReleasing(remoteAdminContext(t.Context()), removalEnv, []string{f.ref.RunID}, func(tx *gorm.DB) error {
		var tombstones int64
		require.NoError(t, tx.Model(&RuntimeRemovedTarget{}).Where("environment_id = ?", removalEnv).Count(&tombstones).Error)
		wrote = tombstones > 0
		return injected
	})
	require.ErrorIs(t, err, injected)
	require.True(t, wrote, "the failure happens after the removal-side tombstone write")
	row := f.receipt(t)
	require.Nil(t, row.HubDisposition)
	require.Nil(t, row.SettledAt)
	var tombstones int64
	require.NoError(t, f.store.svc.db.Model(&RuntimeRemovedTarget{}).Where("environment_id = ?", removalEnv).Count(&tombstones).Error)
	require.Zero(t, tombstones)
	require.Equal(t, activitytypes.StatusRunning, b3Activity(t, f.b1FixtureInternal, f.ref.RunID).Status)
}

// B4.5: an in-flight dispatch or query is cancelled and awaited before the release transaction.
func TestRuntimeRemovalAwaitsInFlightTasks(t *testing.T) {
	for _, kind := range []string{"dispatch", "query"} {
		t.Run(kind, func(t *testing.T) {
			p := &remoteTransportProbe{}
			f := removalFixture(t, p)
			started, stopped := make(chan struct{}), make(chan struct{})
			block := func(ctx context.Context) {
				close(started)
				<-ctx.Done()
				close(stopped)
			}
			if kind == "dispatch" {
				p.execute = func(ctx context.Context, _ activitytypes.RuntimeExecutionEnvelope) (activitytypes.RuntimeExecutionOutcome, error) {
					block(ctx)
					return activitytypes.RuntimeExecutionOutcome{}, ErrRuntimeTransport
				}
				_, err := f.control.Start(t.Context(), f.ref, f.commandValue.Options)
				require.NoError(t, err)
			} else {
				f.unknown(t, f.ref, "transport")
				p.query = func(ctx context.Context, _ activitytypes.RuntimeRunIdentity) (activitytypes.RuntimeExecutionOutcome, error) {
					block(ctx)
					return activitytypes.RuntimeExecutionOutcome{}, ErrRuntimeTransport
				}
				_, _, err := f.control.prepareRefreshInternal(t.Context(), f.ref, true, false, false)
				require.NoError(t, err)
			}
			<-started
			removed := false
			require.NoError(t, f.service.RemoveEnvironmentReleasing(remoteAdminContext(t.Context()), removalEnv, []string{f.ref.RunID}, func(*gorm.DB) error {
				select {
				case <-stopped:
				default:
					t.Error("removal transaction ran while a task was in flight")
				}
				removed = true
				return nil
			}))
			require.True(t, removed)
			require.Equal(t, "released", *f.receipt(t).HubDisposition)
		})
	}
}

// B4.6: each run is released with actor and fixed reason; events publish only after commit.
func TestRuntimeRemovalAuditsAndPublishesAfterCommit(t *testing.T) {
	p := &remoteTransportProbe{}
	f := removalFixture(t, p)
	f.unknown(t, f.ref, "transport")
	other := f.admitRemote(t)
	f.unknown(t, other, "process-continuity")
	events, _, unsubscribe := f.store.svc.Subscribe(removalEnv)
	defer unsubscribe()
	require.NoError(t, f.service.RemoveEnvironmentReleasing(remoteAdminContext(t.Context()), removalEnv, []string{other.RunID, f.ref.RunID}, func(*gorm.DB) error {
		// Delivery is asynchronous; absence can only be observed over a bounded window.
		select {
		case event := <-events:
			t.Errorf("published inside the transaction: %s %s", event.Type, event.ActivityID)
		case <-time.After(500 * time.Millisecond):
		}
		return nil
	}))
	published := map[string]int{}
	for len(published) < 4 {
		select {
		case event := <-events:
			published[event.Type+"/"+event.ActivityID]++
		case <-time.After(5 * time.Second):
			t.Fatalf("missing events: %v", published)
		}
	}
	for _, ref := range []RuntimeRunReference{f.ref, other} {
		var row RuntimeReceipt
		require.NoError(t, f.store.svc.db.First(&row, "run_id = ?", ref.RunID).Error)
		require.Equal(t, "released", *row.HubDisposition)
		require.Equal(t, "example-admin", *row.HubDispositionBy)
		require.Equal(t, "environment-removal", *row.HubDispositionReason)
		require.True(t, row.ReleaseAcknowledged)
		require.Equal(t, 1, published["message/"+ref.RunID])
		require.Equal(t, 1, published["activity/"+ref.RunID])
		require.Equal(t, activitytypes.StatusFailed, b3Activity(t, f.b1FixtureInternal, ref.RunID).Status)
	}
	var tombstones int64
	require.NoError(t, f.store.svc.db.Model(&RuntimeRemovedTarget{}).Where("environment_id = ?", removalEnv).Count(&tombstones).Error)
	require.Positive(t, tombstones)
}

// Release with removal requires a global administrator and a well-formed run list.
func TestRuntimeRemovalReleaseAuthorization(t *testing.T) {
	p := &remoteTransportProbe{}
	f := removalFixture(t, p)
	f.unknown(t, f.ref, "transport")
	var api *common.APIError
	require.ErrorAs(t, f.service.RemoveEnvironmentReleasing(t.Context(), removalEnv, []string{f.ref.RunID}, func(*gorm.DB) error { return nil }), &api)
	require.Equal(t, 403, api.HTTPStatus())
	require.ErrorAs(t, f.service.RemoveEnvironmentReleasing(remoteAdminContext(t.Context()), removalEnv, []string{f.ref.RunID, f.ref.RunID}, func(*gorm.DB) error { return nil }), &api)
	require.Equal(t, 400, api.HTTPStatus())
	require.Nil(t, f.receipt(t).HubDisposition)
}
