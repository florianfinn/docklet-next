// Source: docklet-next/issues/765
// Revision: f014cf8596099b813be482c06294a18319a32add
// Retrieved: 2026-12-03
// License: Apache-2.0
// Deviations: Original final-wait parity fixtures against the real Compose SDK and an elapsed-time Docker HTTP producer.

package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	types "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/flags"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/compose/v5/pkg/compose"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

type finalWaitEvents struct {
	mu        sync.Mutex
	resources []api.Resource
}

func (*finalWaitEvents) Start(context.Context, string) {}
func (*finalWaitEvents) Done(string, bool)             {}
func (e *finalWaitEvents) On(resources ...api.Resource) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.resources = append(e.resources, resources...)
}
func (e *finalWaitEvents) final() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	set := map[string]bool{}
	for _, r := range e.resources {
		if r.Text == api.StatusWaiting || r.Text == api.StatusHealthy || r.Text == api.StatusExited || r.Text == api.StatusError {
			set[fmt.Sprintf("%s|%v|%s|%s", r.ID, r.Status, r.Text, r.Details)] = true
		}
	}
	result := []string{}
	for k := range set {
		result = append(result, k)
	}
	sort.Strings(result)
	return result
}

type waitState struct {
	status, health string
	code           int
	missing        bool
}
type waitReplica struct {
	service string
	state   func(time.Duration) waitState
}
type finalWaitCase struct {
	name      string
	replicas  []waitReplica
	configure func(*types.Project)
	timeout   time.Duration
	cancel    bool
	want      string
	depends   bool
}

func fixedWaitState(status, health string, code int) func(time.Duration) waitState {
	return func(time.Duration) waitState { return waitState{status: status, health: health, code: code} }
}
func timedWaitHealth(after time.Duration, health string) func(time.Duration) waitState {
	return func(elapsed time.Duration) waitState {
		if elapsed < after {
			return waitState{status: "running", health: "starting"}
		}
		return waitState{status: "running", health: health}
	}
}
func waitProject(tc finalWaitCase) *types.Project {
	p := &types.Project{Name: "example", Services: types.Services{}}
	for _, r := range tc.replicas {
		p.Services[r.service] = types.ServiceConfig{Name: r.service, Image: "registry.example.com/app:1"}
	}
	if tc.configure != nil {
		tc.configure(p)
	}
	return p
}

// Snapshot summaries are already running so Start reaches its final wait without
// restarting one-shot or exited fixtures. Inspect is the actual timed producer.
func finalWaitDaemon(t *testing.T, tc finalWaitCase) client.APIClient {
	t.Helper()
	var once sync.Once
	var started time.Time
	labels := func(service string) map[string]string {
		return map[string]string{api.ProjectLabel: "example", api.ServiceLabel: service, api.ConfigHashLabel: "hash", api.OneoffLabel: "False"}
	}
	summaries := []container.Summary{}
	for i, r := range tc.replicas {
		id := fmt.Sprintf("replica-%012d", i)
		summaries = append(summaries, container.Summary{ID: id, Names: []string{fmt.Sprintf("/example-%s-%d", r.service, i+1)}, Labels: labels(r.service), State: container.StateRunning})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			once.Do(func() { started = time.Now() })
			var filters map[string]map[string]bool
			if err := json.Unmarshal([]byte(r.URL.Query().Get("filters")), &filters); err != nil {
				t.Errorf("filters: %v", err)
			}
			if r.URL.Query().Get("all") != "1" {
				t.Error("snapshot must include stopped containers")
			}
			for _, label := range []string{api.ProjectLabel + "=example", api.ConfigHashLabel, api.OneoffLabel + "=False"} {
				if !filters["label"][label] {
					t.Errorf("missing snapshot filter %s", label)
				}
			}
			_ = json.NewEncoder(w).Encode(summaries)
		case strings.HasSuffix(r.URL.Path, "/json"):
			for i, summary := range summaries {
				if !strings.HasSuffix(r.URL.Path, "/containers/"+summary.ID+"/json") {
					continue
				}
				state := tc.replicas[i].state(time.Since(started))
				if state.missing {
					w.WriteHeader(http.StatusNotFound)
					_ = json.NewEncoder(w).Encode(map[string]string{"message": "No such container: " + summary.ID})
					return
				}
				config := map[string]any{"Labels": summary.Labels}
				observed := map[string]any{"Status": state.status, "Running": state.status == "running", "ExitCode": state.code}
				if state.health != "" {
					config["Healthcheck"] = map[string]any{"Test": []string{"CMD", "true"}}
					observed["Health"] = map[string]any{"Status": state.health}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"Id": summary.ID, "Name": summary.Names[0], "Config": config, "State": observed, "NetworkSettings": map[string]any{}})
				return
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	c, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(server.URL, "http://")), client.WithVersion("1.47"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c
}
func runFinalWait(t *testing.T, tc finalWaitCase, sdk bool) (string, []string) {
	t.Helper()
	c := finalWaitDaemon(t, tc)
	p := waitProject(tc)
	events := &finalWaitEvents{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var processor api.EventProcessor = events
	if tc.cancel {
		processor = &finalWaitCancelEvents{finalWaitEvents: events, cancel: cancel}
	}
	var err error
	if sdk {
		cli, e := command.NewDockerCli(command.WithAPIClient(c))
		require.NoError(t, e)
		require.NoError(t, cli.Initialize(flags.NewClientOptions()))
		svc, e := compose.NewComposeService(cli, compose.WithEventProcessor(processor))
		require.NoError(t, e)
		err = svc.Start(ctx, p.Name, api.StartOptions{Project: p, Wait: true, WaitTimeout: tc.timeout})
	} else {
		snapshot, e := composeWaitSnapshot(ctx, c, p.Name)
		require.NoError(t, e)
		err = composeFinalWait(ctx, c, processor, p, snapshot, tc.timeout)
	}
	text := ""
	if err != nil {
		text = err.Error()
	}
	return text, events.final()
}
func TestComposeFinalWaitParity(t *testing.T) {
	healthy := waitReplica{"app", fixedWaitState("running", "healthy", 0)}
	completion := func(p *types.Project) {
		s := p.Services["app"]
		s.DependsOn = types.DependsOnConfig{"job": {Condition: types.ServiceConditionCompletedSuccessfully, Required: true}}
		p.Services["app"] = s
	}
	cases := []finalWaitCase{
		{name: "healthy", replicas: []waitReplica{healthy}},
		{name: "starting_then_healthy", replicas: []waitReplica{{"app", timedWaitHealth(1100*time.Millisecond, "healthy")}}},
		{name: "starting_then_unhealthy", replicas: []waitReplica{{"app", timedWaitHealth(800*time.Millisecond, "unhealthy")}}, want: "container example-app-1 is unhealthy"},
		{name: "exited", replicas: []waitReplica{{"app", fixedWaitState("exited", "healthy", 7)}}, want: "container example-app-1 exited (7)"},
		{name: "no_healthcheck_running", replicas: []waitReplica{{"app", fixedWaitState("running", "", 0)}}},
		{name: "no_healthcheck_not_running", replicas: []waitReplica{{"app", fixedWaitState("created", "", 0)}}, timeout: 1100 * time.Millisecond, want: "application not healthy after 1.1s"},
		{name: "completed_zero", replicas: []waitReplica{healthy, {"job", fixedWaitState("exited", "", 0)}}, configure: completion, depends: true},
		{name: "completed_one", replicas: []waitReplica{healthy, {"job", fixedWaitState("exited", "", 1)}}, configure: completion, depends: true, want: `service "job" didn't complete successfully: exit 1`},
		{name: "scale_two", replicas: []waitReplica{healthy, healthy}, configure: func(p *types.Project) { s := p.Services["app"]; s.Scale = new(2); p.Services["app"] = s }},
		{name: "removed_replica", replicas: []waitReplica{{"app", func(elapsed time.Duration) waitState {
			return waitState{status: "running", health: "starting", missing: elapsed > 200*time.Millisecond}
		}}}, want: "Error response from daemon: No such container: replica-000000000000"},
		{name: "scale_zero", replicas: []waitReplica{healthy}, configure: func(p *types.Project) { p.Services["zero"] = types.ServiceConfig{Name: "zero", Scale: new(0)} }},
		{name: "disabled_profile", replicas: []waitReplica{healthy}, configure: func(p *types.Project) {
			p.DisabledServices = types.Services{"disabled": {Name: "disabled", Profiles: []string{"optional"}}}
		}},
		{name: "deadline", replicas: []waitReplica{{"app", fixedWaitState("running", "starting", 0)}}, timeout: 180 * time.Millisecond, want: "application not healthy after 180ms"},
		{name: "latching", replicas: []waitReplica{{"app", func(elapsed time.Duration) waitState {
			if elapsed > 900*time.Millisecond {
				return waitState{status: "exited", health: "healthy", code: 7}
			}
			return waitState{status: "running", health: "healthy"}
		}}, {"other", timedWaitHealth(1200*time.Millisecond, "healthy")}}},
		{name: "plain_cancel", replicas: []waitReplica{{"app", fixedWaitState("running", "starting", 0)}}, cancel: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.timeout == 0 {
				tc.timeout = 4 * time.Second
			}
			sdk, sdkEvents := runFinalWait(t, tc, true)
			port, portEvents := runFinalWait(t, tc, false)
			require.Equal(t, tc.want, sdk, "SDK outcome")
			require.Equal(t, sdk, port, "port must match SDK")
			if !tc.depends {
				require.Equal(t, sdkEvents, portEvents, "final-wait events")
			}
		})
	}
}

func TestComposeWaitPredicates(t *testing.T) {
	p := &types.Project{Services: types.Services{"app": {Name: "app"}, "zero": {Name: "zero", Scale: new(0)}, "provider": {Name: "provider", Provider: &types.ServiceProviderConfig{Type: "example"}}}, DisabledServices: types.Services{"disabled": {Name: "disabled"}}}
	for _, tc := range []struct {
		name, condition string
		want            bool
	}{
		{"app", types.ServiceConditionStarted, false}, {"app", types.ServiceConditionHealthy, true}, {"zero", types.ServiceConditionHealthy, false}, {"provider", types.ServiceConditionHealthy, false}, {"disabled", types.ServiceConditionHealthy, false},
	} {
		t.Run(tc.name+tc.condition, func(t *testing.T) {
			got, err := composeShouldWait(tc.name, types.ServiceDependency{Condition: tc.condition}, p)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
	_, err := composeShouldWait("missing", types.ServiceDependency{}, p)
	require.Error(t, err)
	for _, tc := range []struct {
		name   string
		labels map[string]string
		want   bool
	}{
		{"regular", map[string]string{api.OneoffLabel: "False"}, true},
		{"no_oneoff_label", map[string]string{}, true},
		{"oneoff", map[string]string{api.OneoffLabel: "True"}, false},
		{"hook", map[string]string{api.HookLabel: "pre_start"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, composeWaitReplica(container.Summary{Labels: tc.labels}))
		})
	}
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{nil, "0123456789ab"}, {[]string{"/alias/app", "/canonical"}, "canonical"}, {[]string{"/alias/app"}, "alias/app"},
	} {
		require.Equal(t, tc.want, composeWaitName(container.Summary{ID: "0123456789abcdef", Names: tc.names}))
	}
}

func TestComposeWaitMissingDependency(t *testing.T) {
	p := &types.Project{Name: "example", Services: types.Services{"app": {Name: "app"}}}
	err := composeFinalWait(t.Context(), nil, &finalWaitEvents{}, p, nil, 0)
	require.EqualError(t, err, "example is missing dependency app")
}

func TestComposeWaitHealthErrors(t *testing.T) {
	for _, tc := range []struct{ health, want string }{
		{"", "container example-app-1 has no healthcheck configured"},
		{"unexpected", `container example-app-1 had unexpected health status "unexpected"`},
		{"unhealthy", "container example-app-1 is unhealthy"},
	} {
		t.Run(tc.health, func(t *testing.T) {
			c := finalWaitDaemon(t, finalWaitCase{replicas: []waitReplica{{"app", fixedWaitState("running", tc.health, 0)}}})
			snapshot, err := composeWaitSnapshot(t.Context(), c, "example")
			require.NoError(t, err)
			e := &finalWaitEvents{}
			err = composeWaitDependency(t.Context(), c, e, "app", types.ServiceConditionHealthy, snapshot)
			require.EqualError(t, err, "dependency failed to start: "+tc.want)
			require.Contains(t, e.final(), fmt.Sprintf("Container example-app-1|%v|%s|dependency app failed to start", api.Error, api.StatusError))
		})
	}
}

func TestComposeWaitCancelCauseHook(t *testing.T) {
	c := finalWaitDaemon(t, finalWaitCase{replicas: []waitReplica{{"app", fixedWaitState("running", "starting", 0)}}})
	snapshot, err := composeWaitSnapshot(t.Context(), c, "example")
	require.NoError(t, err)
	ctx, cancel := context.WithCancelCause(t.Context())
	cause := fmt.Errorf("wait ended by caller")
	e := &finalWaitEvents{}
	// Cancel on the actual Waiting event so cancellation reaches the poll loop.
	eventHook := &finalWaitCancelEvents{finalWaitEvents: e, cancel: func() { cancel(cause) }}
	err = composeFinalWait(ctx, c, eventHook, &types.Project{Name: "example", Services: types.Services{"app": {Name: "app"}}}, snapshot, 0)
	require.NoError(t, err)
	require.ErrorIs(t, context.Cause(ctx), cause)
	require.NoError(t, t.Context().Err())
}

type finalWaitCancelEvents struct {
	*finalWaitEvents
	cancel func()
}

func (e *finalWaitCancelEvents) On(resources ...api.Resource) {
	e.finalWaitEvents.On(resources...)
	for _, r := range resources {
		if r.Text == api.StatusWaiting {
			e.cancel()
		}
	}
}
