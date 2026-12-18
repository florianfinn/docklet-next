// Source: docklet-next/issues/682
// Revision: 99c1b0b8c4dfe56182c72749e092b08202436fa5
// Retrieved: 2026-11-27
// License: Apache-2.0
// Deviations: Original real-transport tests for the combined update's agent phase.

package upgrade

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	core "github.com/florianfinn/docklet-next/backend/internal/selfupdate"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/system"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// fleetOwner configures a hub that is already current, so the plan starts in
// the agent phase and every agent request crosses the real transport.
func fleetOwner(s *Service) {
	s.allowed = func(context.Context, string) (bool, error) { return true, nil }
	s.localCheck = func(context.Context) (dto.SelfUpdateCheck, error) {
		return dto.SelfUpdateCheck{Version: "1.0.1", Eligibility: dto.SelfUpdateEligibility{State: "current"}}, nil
	}
}
func restartHub(t *testing.T, f *updateTransportFixture, start bool) *Service {
	t.Helper()
	hub := NewService(f.db, nil, nil, &config.Config{})
	hub.SetEnvironments(f.hub.environments)
	hub.runningVersion = func() string { return "1.0.1" }
	hub.resolve = f.hub.resolve
	fleetOwner(hub)
	if start {
		require.NoError(t, hub.Start(t.Context()))
		t.Cleanup(hub.Stop)
	}
	return hub
}
func fleetTarget(t *testing.T, s *Service, id string) core.FleetTarget {
	t.Helper()
	plan := readPlan(t, s)
	return *plan.Target(id)
}

func TestFleetAgentsDispatchOnceAcrossRestartDirectAndEdge(t *testing.T) {
	updateStamp(t)
	for _, edge := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "edge"}[edge], func(t *testing.T) {
			f := newUpdateTransport(t, edge)
			configureUpdateFeed(t, f)
			f.currentContract.Store(true)
			closed := httptest.NewServer(http.NotFoundHandler())
			closed.Close()
			require.NoError(t, f.db.Create(&environment.Environment{BaseModel: database.BaseModel{ID: "example-offline"}, Name: "Offline", ApiUrl: closed.URL, Enabled: true, AccessToken: new("example"), CredentialRevision: 1}).Error)
			f.hub.Stop()
			hub := restartHub(t, f, true)
			started, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
			require.NoError(t, err)
			require.Equal(t, "current", started.HubPhase)
			select {
			case <-f.daemon.created:
			case <-time.After(10 * time.Second):
				t.Fatal("agent helper was not started")
			}
			require.Eventually(t, func() bool {
				return fleetTarget(t, hub, f.remote.ID).State == core.TargetReserved && fleetTarget(t, hub, "example-offline").Terminal()
			}, 15*time.Second, 50*time.Millisecond)
			require.Equal(t, "agent.unavailable", fleetTarget(t, hub, "example-offline").Code)
			// A second hub process observes the dispatched operation and never sends again.
			hub.Stop()
			seen := f.postChecks.Load()
			second := restartHub(t, f, true)
			require.Eventually(t, func() bool { return f.postChecks.Load() > seen+1 }, 15*time.Second, 50*time.Millisecond)
			require.EqualValues(t, 1, f.posts.Load())
			second.Stop()
			f.agent.Stop()
			target := fleetTarget(t, second, f.remote.ID)
			require.NoError(t, core.WriteJSON(core.ResultPath(f.agent.data, target.OpID), core.Result{OpID: target.OpID, TargetRef: target.TargetRef, Phase: "healthy"}))
			f.version.Store("1.0.1")
			done, err := f.agent.observer().Advance(t.Context())
			require.NoError(t, err)
			require.True(t, done)
			done, err = second.advanceRemote(t.Context(), second.remoteStore(f.remote.ID))
			require.NoError(t, err)
			require.True(t, done)
			// A third process starts after the agent settled and before the aggregate was written.
			third := restartHub(t, f, true)
			require.Eventually(t, func() bool { return readPlan(t, third).Phase == "settled" }, 10*time.Second, 50*time.Millisecond)
			third.Stop()
			plan := readPlan(t, third)
			require.Equal(t, "settled", plan.Phase)
			require.Equal(t, "partial", plan.Outcome)
			require.Equal(t, "healthy", plan.Target(f.remote.ID).Outcome)
			var parent activity.Activity
			require.NoError(t, f.db.First(&parent, "id=?", started.RunID).Error)
			require.Equal(t, activityDTO.StatusFailed, parent.Status)
			require.Equal(t, "partial", parent.Metadata["jobStatus"])
			var children []activity.Activity
			require.NoError(t, f.db.Where("batch_id=?", started.RunID).Order("environment_id").Find(&children).Error)
			// One child per host: the current hub, the skipped offline agent and the updated agent.
			require.Len(t, children, 3)
			hosts := map[string]bool{}
			for _, child := range children {
				hosts[child.EnvironmentID] = true
			}
			require.Equal(t, map[string]bool{"0": true, "example-offline": true, f.remote.ID: true}, hosts)
			require.EqualValues(t, 1, f.posts.Load())
			f.daemon.mu.Lock()
			creates := len(f.daemon.creates)
			f.daemon.mu.Unlock()
			require.Equal(t, 1, creates)
		})
	}
}

func TestFleetReservedWithoutMarkerIsNeverSent(t *testing.T) {
	updateStamp(t)
	f := newUpdateTransport(t, false)
	configureUpdateFeed(t, f)
	f.currentContract.Store(true)
	f.hub.Stop()
	owner := restartHub(t, f, false)
	_, err := owner.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
	require.NoError(t, err)
	plan := readPlan(t, owner)
	agent := *plan.Target(f.remote.ID)
	// The process reserved the operation and died before its dispatch marker.
	op := core.Operation{OpID: agent.OpID, Role: "agent", EnvironmentID: f.remote.ID, CredentialRevision: agent.CredentialRevision, TargetRef: repository("agent") + ":1.0.1@sha256:" + testDigest, TargetVersion: "1.0.1", Deadline: time.Now().Add(core.OperationTimeout)}
	_, _, err = owner.reserveRun(t.Context(), owner.remoteStore(f.remote.ID), op, "operator", "operator", &fleetLink{parentRunID: plan.RunID, registeredAt: agent.RegisteredAt})
	require.NoError(t, err)
	restarted := restartHub(t, f, true)
	require.Eventually(t, func() bool { return fleetTarget(t, restarted, f.remote.ID).State == core.TargetReserved }, 10*time.Second, 50*time.Millisecond)
	require.Never(t, func() bool { return f.posts.Load() > 0 }, 5*time.Second, 100*time.Millisecond, "a reserved operation without its marker was sent after restart")
}

func TestFleetBusyAgentIsRetriedThenSkipped(t *testing.T) {
	updateStamp(t)
	f := newUpdateTransport(t, false)
	configureUpdateFeed(t, f)
	f.currentContract.Store(true)
	f.hub.Stop()
	hub := restartHub(t, f, false)
	busy := activity.Activity{BaseModel: database.BaseModel{ID: uuid.NewString()}, EnvironmentID: f.remote.ID, Type: activityDTO.TypeJobRun, Status: activityDTO.StatusRunning, StartedAt: time.Now()}
	require.NoError(t, f.db.Create(&busy).Error)
	_, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
	require.NoError(t, err)
	advanceUntil(t, hub, 2)
	target := fleetTarget(t, hub, f.remote.ID)
	require.Equal(t, core.TargetPending, target.State)
	require.NotNil(t, target.BusySince)
	require.NotNil(t, target.NextTry)
	plan := readPlan(t, hub)
	_, err = hub.fleet().Change(t.Context(), plan.FleetID, func(_ *gorm.DB, p *core.FleetPlan) error {
		past := time.Now().Add(-fleetWaitLimit - time.Second)
		p.Target(f.remote.ID).BusySince, p.Target(f.remote.ID).NextTry = &past, nil
		return nil
	})
	require.NoError(t, err)
	advanceUntil(t, hub, 2)
	target = fleetTarget(t, hub, f.remote.ID)
	require.Equal(t, core.TargetSkipped, target.State)
	require.Equal(t, "host.busy", target.Code)
	require.Zero(t, f.posts.Load())
}

func TestFleetRegistryFailureRetriesThenDispatches(t *testing.T) {
	updateStamp(t)
	f := newUpdateTransport(t, false)
	configureUpdateFeed(t, f)
	f.currentContract.Store(true)
	f.hub.Stop()
	hub := restartHub(t, f, false)
	resolve := hub.resolve
	var lookups atomic.Int32
	hub.resolve = func(ctx context.Context, repo, version string, transport http.RoundTripper) (string, error) {
		if lookups.Add(1) == 1 {
			return "", errors.New("registry unavailable")
		}
		return resolve(ctx, repo, version, transport)
	}
	_, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
	require.NoError(t, err)
	advanceUntil(t, hub, 1)
	target := fleetTarget(t, hub, f.remote.ID)
	require.Equal(t, core.TargetPending, target.State)
	require.Empty(t, target.Code)
	require.NotNil(t, target.BusySince)
	require.NotNil(t, target.NextTry)
	require.Equal(t, 15*time.Second, target.NextTry.Sub(*target.BusySince))
	require.Zero(t, f.posts.Load())

	makeFleetRetryDue(t, hub, f.remote.ID, *target.BusySince)
	require.NoError(t, hub.Start(t.Context()))
	t.Cleanup(hub.Stop)
	select {
	case <-f.daemon.created:
	case <-time.After(10 * time.Second):
		t.Fatal("agent helper was not started")
	}
	require.NoError(t, core.WriteJSON(core.ResultPath(f.agent.data, target.OpID), core.Result{OpID: target.OpID, TargetRef: repository("agent") + ":1.0.1@sha256:" + testDigest, Phase: "healthy"}))
	f.version.Store("1.0.1")
	require.Eventually(t, func() bool {
		return readPlan(t, hub).Phase == "settled"
	}, 15*time.Second, 50*time.Millisecond)
	target = fleetTarget(t, hub, f.remote.ID)
	require.Equal(t, "healthy", target.Outcome)
	require.EqualValues(t, 2, lookups.Load())
	require.EqualValues(t, 1, f.posts.Load())
}

func TestFleetRegistryWaitKeepsItsScheduleAndBudgetAcrossRestart(t *testing.T) {
	updateStamp(t)
	f := newUpdateTransport(t, false)
	configureUpdateFeed(t, f)
	f.currentContract.Store(true)
	f.hub.Stop()
	lookups := 0
	f.hub.resolve = func(context.Context, string, string, http.RoundTripper) (string, error) {
		lookups++
		return "", errors.New("registry unavailable")
	}
	hub := restartHub(t, f, false)
	_, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
	require.NoError(t, err)
	advanceUntil(t, hub, 1)
	waiting := fleetTarget(t, hub, f.remote.ID)
	require.Equal(t, core.TargetPending, waiting.State)
	require.NotNil(t, waiting.NextTry)

	restarted := restartHub(t, f, false)
	advanceUntil(t, restarted, 1)
	require.Equal(t, waiting, fleetTarget(t, restarted, f.remote.ID))
	require.Equal(t, 1, lookups)

	makeFleetRetryDue(t, restarted, f.remote.ID, time.Now().UTC().Add(-5*time.Minute-time.Second))
	afterDowntime := restartHub(t, f, false)
	advanceUntil(t, afterDowntime, 1)
	target := fleetTarget(t, afterDowntime, f.remote.ID)
	require.Equal(t, core.TargetSkipped, target.State)
	require.Equal(t, "update.check-unavailable", target.Code)
	require.Equal(t, 2, lookups)
	require.Zero(t, f.posts.Load())
}

func makeFleetRetryDue(t *testing.T, hub *Service, id string, since time.Time) {
	t.Helper()
	plan := readPlan(t, hub)
	_, err := hub.fleet().Change(t.Context(), plan.FleetID, func(_ *gorm.DB, p *core.FleetPlan) error {
		target := p.Target(id)
		next := time.Now().UTC().Add(-time.Second)
		target.BusySince, target.NextTry = &since, &next
		return nil
	})
	require.NoError(t, err)
}

func TestFleetWaitBudgetIsSharedAcrossCauses(t *testing.T) {
	for _, causes := range [][2]string{{"host.busy", "update.check-unavailable"}, {"update.check-unavailable", "host.busy"}} {
		t.Run(causes[0], func(t *testing.T) {
			db := updateDB(t)
			hub := newFleetHub(t, db, "1.0.1", "1.0.1")
			const id = "example"
			addHosts(t, db, id)
			plan := seedAgentPlan(t, hub.Service, id)
			now := time.Now().UTC()
			ctx := t.Context()
			require.NoError(t, hub.applyAgentStep(ctx, plan, *plan.Target(id), agentStep{wait: causes[0]}, now))
			target := fleetTarget(t, hub.Service, id)
			require.NotNil(t, target.BusySince)
			require.True(t, now.Equal(*target.BusySince))
			require.NoError(t, hub.applyAgentStep(ctx, plan, target, agentStep{wait: causes[1]}, now.Add(4*time.Minute+55*time.Second)))
			target = fleetTarget(t, hub.Service, id)
			require.Equal(t, core.TargetPending, target.State)
			require.NotNil(t, target.BusySince)
			require.NotNil(t, target.NextTry)
			require.True(t, now.Equal(*target.BusySince))
			require.True(t, now.Add(5*time.Minute).Equal(*target.NextTry))
			require.NoError(t, hub.applyAgentStep(ctx, plan, target, agentStep{wait: causes[1]}, now.Add(5*time.Minute)))
			target = fleetTarget(t, hub.Service, id)
			require.Equal(t, core.TargetSkipped, target.State)
			require.Equal(t, causes[1], target.Code)
		})
	}
}

func TestFleetAgentVersionAndIdentityDecisions(t *testing.T) {
	updateStamp(t)
	for name, c := range map[string]struct{ version, code, outcome string }{
		"current":  {version: "1.0.1", code: dto.FleetCurrent, outcome: "success"},
		"newer":    {version: "1.0.2", code: dto.FleetNewerThanHub, outcome: "partial"},
		"rotation": {version: "1.0.0", code: dto.FleetTargetChanged, outcome: "partial"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newUpdateTransport(t, false)
			configureUpdateFeed(t, f)
			f.currentContract.Store(true)
			f.hub.Stop()
			hub := restartHub(t, f, false)
			_, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
			require.NoError(t, err)
			// The agent changes after admission; the frozen target is never downgraded.
			f.version.Store(c.version)
			if name == "rotation" {
				require.NoError(t, f.db.Model(&f.remote).Update("credential_revision", f.remote.CredentialRevision+1).Error)
			}
			advanceUntil(t, hub, 2)
			plan := readPlan(t, hub)
			require.Equal(t, c.code, plan.Target(f.remote.ID).Code)
			require.Equal(t, c.outcome, plan.Outcome)
			require.Zero(t, f.posts.Load())
		})
	}
}

func TestFleetReservationFencesReplacedRegistration(t *testing.T) {
	updateStamp(t)
	f := newUpdateTransport(t, false)
	f.hub.Stop()
	store := f.hub.remoteStore(f.remote.ID)
	op := core.Operation{OpID: core.FleetOpID("example-fleet", f.remote.ID), Role: "agent", EnvironmentID: f.remote.ID, CredentialRevision: f.remote.CredentialRevision, TargetRef: repository("agent") + ":1.0.1@sha256:" + testDigest, TargetVersion: "1.0.1", Deadline: time.Now().Add(core.OperationTimeout)}
	_, _, err := f.hub.reserveRun(t.Context(), store, op, "operator", "operator", &fleetLink{parentRunID: "example-parent", registeredAt: f.remote.CreatedAt.Add(-time.Hour)})
	require.True(t, core.HasCode(err, dto.FleetTargetChanged), err)
	current, err := store.Read(t.Context())
	require.NoError(t, err)
	require.Nil(t, current, "a replaced registration was reserved")
}

// The preview applies admission's rule, so a current hub offers the action only for agents admission counts (#797).
func TestFleetPreviewNamesOnlyAgentsAdmissionCounts(t *testing.T) {
	updateStamp(t)
	for name, version := range map[string]string{"below": "1.0.0", "current": "1.0.1", "newer": "1.0.2", "old-contract": "1.0.0", "none": ""} {
		t.Run(name, func(t *testing.T) {
			f := newUpdateTransport(t, false)
			configureUpdateFeed(t, f)
			f.currentContract.Store(name != "old-contract")
			f.hub.Stop()
			if name == "none" {
				require.NoError(t, f.db.Delete(&f.remote).Error)
			} else {
				f.version.Store(version)
			}
			hub := restartHub(t, f, false)
			preview, err := hub.FleetPreview(t.Context())
			require.NoError(t, err)
			want := []string{}
			if name == "below" {
				want = []string{f.remote.ID}
			}
			require.Equal(t, dto.FleetUpdatePreview{TargetVersion: "1.0.1", Below: want}, preview)
			_, err = hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
			if name == "below" {
				require.NoError(t, err)
			} else {
				require.True(t, core.HasCode(err, dto.FleetCurrent), err)
			}
		})
	}
}

// The starting browser's request id is stored with the plan and read back, so a lost reply can be matched (#799).
func TestFleetStatusEchoesTheStartingRequest(t *testing.T) {
	updateStamp(t)
	f := newUpdateTransport(t, false)
	configureUpdateFeed(t, f)
	f.currentContract.Store(true)
	f.hub.Stop()
	f.version.Store("1.0.0")
	hub := restartHub(t, f, false)
	_, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1", RequestID: "browser-request-1"}, "operator", "operator")
	require.NoError(t, err)
	status, err := hub.FleetStatus(t.Context())
	require.NoError(t, err)
	require.Equal(t, "browser-request-1", status.RequestID)
	plan, _, err := hub.fleet().Read(t.Context())
	require.NoError(t, err)
	require.Equal(t, "browser-request-1", plan.RequestID)
}

func TestFleetCurrentHubNeedsAnAgentBelowTarget(t *testing.T) {
	updateStamp(t)
	for name, version := range map[string]string{"current": "1.0.1", "newer": "1.0.2", "old-contract": "1.0.0", "none": ""} {
		t.Run(name, func(t *testing.T) {
			f := newUpdateTransport(t, false)
			configureUpdateFeed(t, f)
			f.currentContract.Store(name != "old-contract")
			f.hub.Stop()
			if name == "none" {
				require.NoError(t, f.db.Delete(&f.remote).Error)
			} else {
				f.version.Store(version)
			}
			hub := restartHub(t, f, false)
			_, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
			require.True(t, core.HasCode(err, dto.FleetCurrent), err)
			plan, _, err := hub.fleet().Read(t.Context())
			require.NoError(t, err)
			require.Nil(t, plan, "a no-op combined update was admitted")
		})
	}
}
