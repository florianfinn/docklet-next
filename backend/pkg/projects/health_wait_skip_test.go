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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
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
// request and the reporter's freeze cannot turn a pending service into done or error, nor a verified
// one (e.g. a confirmed job whose sibling replica fails late) into error.
func TestHealthWaitSkipRowsFollowTheDecision(t *testing.T) {
	for name, late := range map[string]api.Resource{
		"pending-healthy":  {ID: "Container example-app-1", Status: api.Done, Text: api.StatusHealthy},
		"pending-error":    {ID: "Container example-app-1", Status: api.Error, Text: api.StatusError},
		"verified-error":   {ID: "Container example-db-1", Status: api.Error, Text: api.StatusError, Details: `service "db" didn't complete successfully: exit 3`},
		"verified-waiting": {ID: "Container example-db-1", Status: api.Working, Text: api.StatusWaiting},
	} {
		t.Run(name, func(t *testing.T) {
			var patch map[string]any
			reporter := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			project := waitProject(finalWaitCase{replicas: []waitReplica{{service: "app"}, {service: "db"}}})
			reporter.ConfigureProject(project)
			reporter.Phase("deploy")
			for _, id := range []string{"Container example-app-1", "Container example-db-1"} {
				reporter.On(api.Resource{ID: id, Status: api.Done, Text: api.StatusStarted}, api.Resource{ID: id, Status: api.Working, Text: api.StatusWaiting})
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

// The final wait's own terminal probe result decides first: a skip requested while the failure is
// being reported or before settlement is refused, and the wait returns that service error even when reporting it (events
// or metadata) outlasts the deadline.
func TestHealthWaitSkipFailedProbeWins(t *testing.T) {
	completes := func(p *types.Project) {
		app := p.Services["app"]
		app.DependsOn = types.DependsOnConfig{"job": {Condition: types.ServiceConditionCompletedSuccessfully, Required: true}}
		p.Services["app"] = app
	}
	for _, tc := range []struct {
		name      string
		replicas  []waitReplica
		configure func(*types.Project)
		want      string
	}{
		{"unhealthy", []waitReplica{{"app", fixedWaitState("running", "unhealthy", 0)}}, nil, "container example-app-1 is unhealthy"},
		{"paused-unhealthy", []waitReplica{{"app", fixedWaitState("paused", "unhealthy", 0)}}, nil, "container example-app-1 is unhealthy"},
		{"exited", []waitReplica{{"app", fixedWaitState("exited", "", 0)}}, nil, "container example-app-1 exited (0)"},
		{"oneshot-failure", []waitReplica{{"app", fixedWaitState("running", "", 0)}, {"job", fixedWaitState("exited", "", 3)}}, completes, `service "job" didn't complete successfully: exit 3`},
	} {
		stalls := []string{"metadata"}
		if tc.configure != nil {
			stalls = append(stalls, "events") // only the completion condition reports an error event
		}
		for _, stall := range stalls {
			t.Run(tc.name+"/"+stall, func(t *testing.T) {
				c := finalWaitDaemon(t, finalWaitCase{replicas: tc.replicas})
				p := waitProject(finalWaitCase{replicas: tc.replicas, configure: tc.configure})
				snapshot, err := composeWaitSnapshot(t.Context(), c, "example")
				require.NoError(t, err)
				var armed atomic.Bool
				var h *HealthWaitSkip
				h = NewHealthWaitSkip(t.Context(), func() {
					if stall == "metadata" && armed.Load() {
						time.Sleep(1500 * time.Millisecond)
					}
				})
				ctx := h.begin(t.Context())
				defer h.cancel(nil)
				h.ConfirmInvalidated()
				answer := ""
				events := &healthSkipProbeEvents{onError: func() {
					answer = h.Request()
					if stall == "events" {
						time.Sleep(1500 * time.Millisecond)
					}
				}}
				err = composeFinalWait(ctx, c, events, p, snapshot, time.Second, h.ready, func() { armed.Store(true) })
				armed.Store(false)
				if answer == "" {
					answer = h.Request() // between the probe's return and settlement
				}
				require.ErrorContains(t, err, tc.want)
				require.Equal(t, "finished", answer)
				require.False(t, h.finish(err))
				require.False(t, h.Skipped())
			})
		}
	}
	h, _ := readySkip(t)
	h.expect("app-1", "app", "Container example-app-1")
	h.observe("app-1", &container.State{Status: container.StateRunning, Health: &container.Health{Status: container.Starting}}, false)
	require.Equal(t, "accepted", h.Request(), "a starting probe keeps the wait skippable")
	require.Equal(t, []string{"app"}, h.Pending())
}

type healthSkipProbeEvents struct {
	finalWaitEvents
	onError func()
	once    sync.Once
}

func (e *healthSkipProbeEvents) On(resources ...api.Resource) {
	e.finalWaitEvents.On(resources...)
	for _, r := range resources {
		if r.Status == api.Error {
			e.once.Do(e.onError)
		}
	}
}

// A one-shot dependency that Compose confirmed during Start never reaches the final wait's probe; its
// confirmed exit still counts as verified, before or after the wait registers it, and a later probe
// of a still-running sibling replica does not undo it.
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
			sibling := api.Resource{ID: "Container example-migrate-2", Status: api.Done, Text: api.StatusExited}
			events.On(api.Resource{ID: "Container example-migrate-1", Status: api.Working, Text: api.StatusWaiting})
			if early {
				events.On(exit, sibling)
			}
			h.begin(t.Context())
			defer h.cancel(nil)
			h.ConfirmInvalidated()
			h.expect("app-1", "app", "Container example-app-1")
			h.expect("migrate-1", "migrate", "Container example-migrate-1")
			h.expect("migrate-2", "migrate", "Container example-migrate-2")
			events.On(api.Resource{ID: "Container example-app-1", Status: api.Working, Text: api.StatusWaiting})
			h.ready()
			if !early {
				events.On(exit, sibling)
			}
			// Compose confirmed the job when one replica exited; the final wait then probes the other.
			h.observe("migrate-1", &container.State{Status: container.StateRunning}, true)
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

// The service whose result decided the failure supplies the returned error, even when another service
// fails later and reaches the errgroup first. Ordering is explicit, not timed: late fails only after
// job decided, and job's report is held until the errgroup recorded late's error and cancelled.
func TestHealthWaitSkipDecidingFailureIsReturned(t *testing.T) {
	var jobDecided atomic.Bool
	lateExit := func(time.Duration) waitState {
		if !jobDecided.Load() {
			return waitState{status: "running"}
		}
		return waitState{status: "exited", code: 4}
	}
	replicas := []waitReplica{{"job", fixedWaitState("exited", "", 3)}, {"late", lateExit}}
	c := &healthSkipGroupClient{APIClient: finalWaitDaemon(t, finalWaitCase{replicas: replicas})}
	p := waitProject(finalWaitCase{replicas: replicas, configure: func(p *types.Project) {
		p.Services["web"] = types.ServiceConfig{Name: "web", Image: "registry.example.com/app:1", Scale: new(0), DependsOn: types.DependsOnConfig{
			"job":  {Condition: types.ServiceConditionCompletedSuccessfully, Required: true},
			"late": {Condition: types.ServiceConditionCompletedSuccessfully, Required: true},
		}}
	}})
	snapshot, err := composeWaitSnapshot(t.Context(), c, "example")
	require.NoError(t, err)
	h := NewHealthWaitSkip(t.Context(), nil)
	ctx := h.begin(t.Context())
	defer h.cancel(nil)
	h.ConfirmInvalidated()
	var held atomic.Bool
	events := &healthSkipJobEvents{hold: func() {
		// Runs on job's goroutine after job's decision; late may fail from now on.
		jobDecided.Store(true)
		// The timer only guards against a hang; the errgroup's cancellation orders the two returns.
		select {
		case <-c.group().Done():
			// The group cancels with the error it recorded; the parent deadline would carry another cause.
			cause := context.Cause(c.group())
			held.Store(cause != nil && cause.Error() == `service "late" didn't complete successfully: exit 4`)
		case <-time.After(5 * time.Second):
		}
	}}
	err = composeFinalWait(ctx, c, events, p, snapshot, 5*time.Second, h.ready)
	require.True(t, held.Load(), "the errgroup recorded late's failure while job was still reporting")
	require.EqualError(t, err, `service "job" didn't complete successfully: exit 3`)
	require.Equal(t, "finished", h.Request())
	require.False(t, h.finish(err))
}

// healthSkipJobEvents holds only job's error report; other services report freely.
type healthSkipJobEvents struct {
	finalWaitEvents
	hold func()
}

func (e *healthSkipJobEvents) On(resources ...api.Resource) {
	e.finalWaitEvents.On(resources...)
	for _, r := range resources {
		if r.Status == api.Error && r.ID == "Container example-job-1" {
			e.hold()
		}
	}
}

// healthSkipGroupClient exposes the errgroup context the final wait's probes run under.
type healthSkipGroupClient struct {
	client.APIClient
	mu  sync.Mutex
	ctx context.Context
}

func (c *healthSkipGroupClient) ContainerInspect(ctx context.Context, id string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	c.mu.Lock()
	if c.ctx == nil {
		c.ctx = ctx
	}
	c.mu.Unlock()
	return c.APIClient.ContainerInspect(ctx, id, options)
}

func (c *healthSkipGroupClient) group() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ctx
}

// Only state changes publish eligibility: refusals and a repeated invalidation write nothing.
func TestHealthWaitSkipNotifiesOnlyOnChange(t *testing.T) {
	var calls atomic.Int32
	h := NewHealthWaitSkip(t.Context(), func() { calls.Add(1) })
	require.Equal(t, "not-waiting", h.Request())
	h.ConfirmInvalidated()
	require.Zero(t, calls.Load(), "refusal and invalidation before setup change nothing")
	h.begin(t.Context())
	defer h.cancel(nil)
	h.ready()
	require.EqualValues(t, 1, calls.Load(), "setup publishes")
	h.ConfirmInvalidated()
	require.EqualValues(t, 1, calls.Load(), "a repeated invalidation changes nothing")
	require.Equal(t, "accepted", h.Request())
	require.EqualValues(t, 2, calls.Load())
	require.Equal(t, "already-requested", h.Request())
	require.EqualValues(t, 2, calls.Load(), "a refused request writes nothing")
	failed := NewHealthWaitSkip(t.Context(), func() { calls.Add(1) })
	failedCtx := failed.begin(t.Context())
	defer failed.cancel(nil)
	failed.ConfirmInvalidated()
	failed.ready()
	before := calls.Load()
	failed.fail(failedCtx, errors.New("container example-app-1 is unhealthy"))
	require.Equal(t, before, calls.Load(), "the probe decision publishes nothing")
	require.Equal(t, "finished", failed.Request())
	require.Equal(t, before+1, calls.Load(), "a finished answer clears the still published control")
}
