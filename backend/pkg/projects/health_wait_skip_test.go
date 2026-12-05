// Source: docklet-next/issues/765
// Revision: 289d713c77785b9a06e54418fc64af4e5188f62e
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original decision-order and bounded observation tests.

package projects

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

func readySkip(t *testing.T) (*HealthWaitSkip, context.Context) {
	t.Helper()
	h := NewHealthWaitSkip(t.Context(), nil)
	ctx := h.begin(t.Context())
	t.Cleanup(func() { h.cancel(nil) })
	h.ConfirmInvalidated()
	h.ready()
	return h, ctx
}
func TestHealthWaitSkipGates(t *testing.T) {
	h := NewHealthWaitSkip(t.Context(), nil)
	require.Equal(t, "not-waiting", h.Request())
	h.begin(t.Context())
	defer h.cancel(nil)
	h.ready()
	require.False(t, h.Eligible())
	require.Equal(t, "not-waiting", h.Request(), "invalidation must be confirmed")
	h.ConfirmInvalidated()
	require.True(t, h.Eligible())
	require.Equal(t, "accepted", h.Request())
	require.False(t, h.Eligible())
}
func TestHealthWaitSkipResultOrder(t *testing.T) {
	for _, err := range []error{nil, errors.New("inspect failed")} {
		h, _ := readySkip(t)
		require.False(t, h.finish(err))
		require.Equal(t, "finished", h.Request())
		require.False(t, h.Skipped())
		h, ctx := readySkip(t)
		require.Equal(t, "accepted", h.Request())
		require.ErrorIs(t, context.Cause(ctx), errHealthWaitSkipped)
		require.True(t, h.finish(err), "an in-flight result cannot undo acceptance")
		require.Equal(t, "already-requested", h.Request())
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	h := NewHealthWaitSkip(t.Context(), nil)
	h.begin(ctx)
	defer h.cancel(nil)
	h.ready()
	h.ConfirmInvalidated()
	require.Equal(t, "finished", h.Request())
	require.False(t, h.Eligible())
}
func TestHealthWaitSkipOwnerCancellation(t *testing.T) {
	for _, skipFirst := range []bool{false, true} {
		owner, cancel := context.WithCancel(t.Context())
		h := NewHealthWaitSkip(owner, nil)
		h.begin(owner)
		defer h.cancel(nil)
		h.ready()
		h.ConfirmInvalidated()
		if skipFirst {
			require.Equal(t, "accepted", h.Request())
		}
		cancel()
		require.Equal(t, "cancelled", h.Request())
		require.False(t, h.Eligible())
	}
}
func TestHealthWaitSkipFrozenLists(t *testing.T) {
	h, _ := readySkip(t)
	for i := 0; i < 40; i++ {
		h.expect(fmt.Sprint(i), fmt.Sprintf("service-%02d", i), "Container "+fmt.Sprint(i))
	}
	h.expect("starting", "warming", "Container starting")
	h.observe("starting", &container.State{Status: container.StateRunning, Health: &container.Health{Status: container.Starting}}, false)
	h.expect("oneshot", "migration", "Container oneshot")
	h.observe("oneshot", &container.State{Status: container.StateRunning}, true)
	h.expect("healthy", "ready", "Container healthy")
	h.observe("healthy", &container.State{Status: container.StateRunning}, false)
	require.Equal(t, "accepted", h.Request())
	p := h.Params()
	require.Len(t, p["awaitingVerification"], 32)
	require.Equal(t, []string{"warming"}, p["starting"])
	require.Equal(t, []string{"migration"}, p["notRunningOrCompleted"])
	h.observe("starting", &container.State{Status: container.StateRunning}, false)
	require.Equal(t, p, h.Params(), "observations freeze at acceptance")
	p["starting"].([]string)[0] = "changed"
	require.Equal(t, []string{"warming"}, h.Params()["starting"])
}
func TestHealthWaitSkipSetupFailure(t *testing.T) {
	h := NewHealthWaitSkip(t.Context(), nil)
	ctx := h.begin(t.Context())
	defer h.cancel(nil)
	h.ConfirmInvalidated()
	err := composeFinalWait(ctx, nil, &discardWaitEvents{}, waitProject(finalWaitCase{replicas: []waitReplica{{service: "app"}}}), nil, time.Second, h.ready)
	require.ErrorContains(t, err, "missing dependency")
	require.Equal(t, "not-waiting", h.Request())
}

func TestHealthWaitSkipConcurrentFirstWins(t *testing.T) {
	for i := 0; i < 100; i++ {
		h, _ := readySkip(t)
		gate := make(chan struct{})
		decision := make(chan string, 1)
		result := make(chan bool, 1)
		go func() { <-gate; decision <- h.Request() }()
		go func() { <-gate; result <- h.finish(errors.New("probe failed")) }()
		close(gate)
		answer, skipped := <-decision, <-result
		require.Equal(t, answer == "accepted", skipped)
		require.Equal(t, skipped, h.Skipped())
	}
}

func TestHealthWaitSkipMetadataAndRows(t *testing.T) {
	var patch map[string]any
	reporter := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	project := waitProject(finalWaitCase{replicas: []waitReplica{{service: "app"}}})
	reporter.ConfigureProject(project)
	reporter.Phase("deploy")
	reporter.On(api.Resource{ID: "Container example-app-1", Status: api.Working, Text: api.StatusWaiting})
	var h *HealthWaitSkip
	h = NewHealthWaitSkip(t.Context(), func() { reporter.HealthWaitState(h.Eligible(), h.Skipped(), h.Pending()) })
	h.begin(t.Context())
	defer h.cancel(nil)
	h.ConfirmInvalidated()
	require.Nil(t, patch["healthWait"])
	h.expect("app-1", "app", "Container example-app-1")
	h.ready()
	require.Equal(t, map[string]any{"skippable": true}, patch["healthWait"])
	require.Equal(t, "accepted", h.Request())
	require.Nil(t, patch["healthWait"])
	require.Equal(t, "skipped", serviceRows(t, patch)["app"]["health"])
	reporter.On(api.Resource{ID: "Container example-app-1", Status: api.Error, Text: api.StatusError})
	reporter.Flush(true)
	require.Equal(t, "skipped", serviceRows(t, patch)["app"]["health"], "late cancellation events do not rewrite accepted rows")
}

// The decision freezes rows and warning together: a final-wait event that lands between the accepted
// request and the reporter's freeze cannot turn a pending service into done or error.
func TestHealthWaitSkipRowsFollowTheDecision(t *testing.T) {
	for _, late := range []api.Resource{
		{ID: "Container example-app-1", Status: api.Done, Text: api.StatusHealthy},
		{ID: "Container example-app-1", Status: api.Error, Text: api.StatusError},
	} {
		t.Run(late.Text, func(t *testing.T) {
			var patch map[string]any
			reporter := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			project := waitProject(finalWaitCase{replicas: []waitReplica{{service: "app"}, {service: "db"}}})
			reporter.ConfigureProject(project)
			reporter.Phase("deploy")
			for _, id := range []string{"Container example-app-1", "Container example-db-1"} {
				reporter.On(api.Resource{ID: id, Status: api.Working, Text: api.StatusWaiting})
			}
			var h *HealthWaitSkip
			h = NewHealthWaitSkip(t.Context(), func() {
				if h.Skipped() {
					// The in-flight probe answers after the decision, before the freeze.
					reporter.On(late)
				}
				reporter.HealthWaitState(h.Eligible(), h.Skipped(), h.Pending())
			})
			h.begin(t.Context())
			defer h.cancel(nil)
			h.ConfirmInvalidated()
			h.ready()
			h.expect("app-1", "app", "Container example-app-1")
			h.expect("db-1", "db", "Container example-db-1")
			h.observe("db-1", &container.State{Status: container.StateRunning}, false)
			reporter.On(api.Resource{ID: "Container example-db-1", Status: api.Done, Text: api.StatusHealthy})
			require.Equal(t, "accepted", h.Request())
			require.Equal(t, []string{"app"}, h.Params()["awaitingVerification"])
			rows := serviceRows(t, patch)
			require.Equal(t, "skipped", rows["app"]["health"])
			require.Equal(t, "done", rows["db"]["health"])
			before := serviceRows(t, patch)
			reporter.On(api.Resource{ID: "Container example-db-1", Status: api.Error, Text: api.StatusError}, api.Resource{ID: "Container example-app-1", Status: api.Working, Text: api.StatusWaiting})
			reporter.Flush(true)
			require.Equal(t, before, serviceRows(t, patch), "results after the decision no longer count")
		})
	}
}

// A definitive probe failure is the wait's genuine result: a skip requested afterwards is refused, so
// the service keeps its failure instead of reading verified or skipped.
func TestHealthWaitSkipFailedProbeWins(t *testing.T) {
	for name, probe := range map[string]struct {
		state     *container.State
		completed bool
	}{
		"unhealthy":       {&container.State{Status: container.StateRunning, Health: &container.Health{Status: container.Unhealthy}}, false},
		"exited":          {&container.State{Status: container.StateExited, ExitCode: 0}, false},
		"oneshot-failure": {&container.State{Status: container.StateExited, ExitCode: 1}, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := readySkip(t)
			h.expect("app-1", "app", "Container example-app-1")
			h.observe("app-1", probe.state, probe.completed)
			require.False(t, h.Eligible())
			require.Equal(t, "finished", h.Request())
			require.False(t, h.finish(errors.New("container example-app-1 is unhealthy")))
			require.False(t, h.Skipped())
		})
	}
	h, _ := readySkip(t)
	h.expect("app-1", "app", "Container example-app-1")
	h.observe("app-1", &container.State{Status: container.StateRunning, Health: &container.Health{Status: container.Starting}}, false)
	require.Equal(t, "accepted", h.Request(), "a starting probe keeps the wait skippable")
	require.Equal(t, []string{"app"}, h.Pending())
}

// A one-shot dependency that Compose confirmed during Start never reaches the final wait's probe; its
// confirmed exit still counts as verified, before or after the wait registers it.
func TestHealthWaitSkipConfirmedOneShot(t *testing.T) {
	for _, early := range []bool{true, false} {
		t.Run(fmt.Sprint("early=", early), func(t *testing.T) {
			var patch map[string]any
			reporter := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			reporter.ConfigureProject(waitProject(finalWaitCase{replicas: []waitReplica{{service: "app"}, {service: "migrate"}}}))
			reporter.Phase("deploy")
			var h *HealthWaitSkip
			h = NewHealthWaitSkip(t.Context(), func() { reporter.HealthWaitState(h.Eligible(), h.Skipped(), h.Pending()) })
			events := deployEventTee{plain: &discardWaitEvents{}, reporter: reporter, skip: h}
			exit := api.Resource{ID: "Container example-migrate-1", Status: api.Done, Text: api.StatusExited}
			events.On(api.Resource{ID: "Container example-migrate-1", Status: api.Working, Text: api.StatusWaiting})
			if early {
				events.On(exit)
			}
			h.begin(t.Context())
			defer h.cancel(nil)
			h.ConfirmInvalidated()
			h.expect("app-1", "app", "Container example-app-1")
			h.expect("migrate-1", "migrate", "Container example-migrate-1")
			events.On(api.Resource{ID: "Container example-app-1", Status: api.Working, Text: api.StatusWaiting})
			h.ready()
			if !early {
				events.On(exit)
			}
			require.Equal(t, "accepted", h.Request())
			require.Equal(t, []string{"app"}, h.Pending())
			require.Equal(t, []string{"app"}, h.Params()["awaitingVerification"])
			require.Empty(t, h.Params()["notRunningOrCompleted"])
			rows := serviceRows(t, patch)
			require.Equal(t, "skipped", rows["app"]["health"])
			require.Equal(t, "done", rows["migrate"]["health"])
		})
	}
}
