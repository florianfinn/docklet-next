// Source: docklet-next/issues/764
// Revision: 99e6556a0396a3d3a1603304a609c2d3e82c6371
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original real Compose SDK wait tests against an isolated HTTP fake.

package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/flags"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/compose/v5/pkg/compose"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

func TestCoordinatorComposeWaitFailures(t *testing.T) {
	for _, tc := range []struct{ name, container, status, failure string }{
		{"default", "example-app-1", "unhealthy", "unhealthy"},
		{"custom", "custom-app", "unhealthy", "unhealthy"},
		{"replica", "example-app-2", "unhealthy", "unhealthy"},
		{"exited", "example-app-1", "exited", "exited"},
		{"timeout", "example-app-1", "starting", "timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var patch map[string]any
			r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			model := &composetypes.Project{Name: "example", Services: composetypes.Services{"app": {Name: "app", Image: "example/app:1"}, "sibling": {Name: "sibling", Image: "example/app:1"}}}
			if tc.name == "custom" {
				s := model.Services["app"]
				s.ContainerName = tc.container
				model.Services["app"] = s
			}
			labels := func(service string) map[string]string {
				return map[string]string{api.ProjectLabel: "example", api.ServiceLabel: service, api.ConfigHashLabel: "hash", api.ContainerNumberLabel: "1"}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(req.URL.Path, "/containers/json"):
					_ = json.NewEncoder(w).Encode([]any{map[string]any{"Id": "app-id", "Names": []string{"/" + tc.container}, "State": "running", "Labels": labels("app")}, map[string]any{"Id": "sibling-id", "Names": []string{"/example-sibling-1"}, "State": "running", "Labels": labels("sibling")}})
				case strings.HasSuffix(req.URL.Path, "/json"):
					name, status := tc.container, tc.status
					if strings.Contains(req.URL.Path, "sibling-id") {
						name, status = "example-sibling-1", "healthy"
					}
					state := "running"
					if status == "exited" {
						state = "exited"
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"Id": "app-id", "Name": "/" + name, "Config": map[string]any{"Labels": labels("app"), "Healthcheck": map[string]any{"Test": []string{"CMD", "true"}}}, "State": map[string]any{"Status": state, "Running": state == "running", "ExitCode": 7, "Health": map[string]any{"Status": status}}, "NetworkSettings": map[string]any{}})
				default:
					http.NotFound(w, req)
				}
			}))
			defer server.Close()
			cliClient, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(server.URL, "http://")), client.WithVersion("1.47"))
			require.NoError(t, err)
			defer cliClient.Close()
			cli, err := command.NewDockerCli(command.WithAPIClient(cliClient))
			require.NoError(t, err)
			require.NoError(t, cli.Initialize(flags.NewClientOptions()))
			sdk, err := compose.NewComposeService(cli, compose.WithEventProcessor(waitTestEvents{r}))
			require.NoError(t, err)
			coordinator := NewCoordinator(projecttypes.ComposeCommands{Up: func(ctx context.Context, p *composetypes.Project, _ []string, _, _, _ bool, _ map[string]registry.AuthConfig, _ time.Duration) error {
				return sdk.Start(ctx, p.Name, api.StartOptions{Project: p, Wait: true, WaitTimeout: 1100 * time.Millisecond})
			}})
			_, err = coordinator.Deploy(WithDeployReporter(t.Context(), r), projecttypes.ComposeDeployment{Load: func(context.Context) (*composetypes.Project, error) { return model, nil }, ResolveImages: func(context.Context) (projecttypes.ComposeImageOperations, error) {
				return projecttypes.ComposeImageOperations{Exists: func(context.Context, string) (bool, error) { return true, nil }}, nil
			}, Progress: io.Discard, Options: &projecttypes.DeployOptions{PullPolicy: "never"}})
			require.Error(t, err)
			r.Flush(true)
			rows := serviceRows(t, patch)
			require.Equal(t, tc.failure, rows["app"]["failure"], err.Error())
			require.NotContains(t, rows["sibling"], "failure")
			if tc.failure == "exited" {
				require.Equal(t, 7, rows["app"]["exitCode"])
			}
		})
	}
}

type waitTestEvents struct{ r *DeployReporter }

func (e waitTestEvents) Start(context.Context, string) {}
func (e waitTestEvents) Done(string, bool)             {}
func (e waitTestEvents) On(events ...api.Resource)     { e.r.On(events...) }

func TestDeployFailureRecognitionGuards(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.ConfigureProject(&composetypes.Project{Name: "example", Services: composetypes.Services{"app": {Name: "app"}, "custom": {Name: "custom", ContainerName: "example-app-1"}}})
	for _, err := range []error{context.Canceled, context.DeadlineExceeded, errors.New("port conflict"), errors.New("container unknown is unhealthy"), errors.New("application not healthy after nonsense")} {
		r.ObserveUpFailure(err)
	}
	r.Flush(true)
	for _, row := range serviceRows(t, patch) {
		require.NotContains(t, row, "failure")
	}
	r.ObserveUpFailure(fmt.Errorf("wrapped: %w", errors.Join(errors.New("container example-app-1 is unhealthy"), errors.New("container example-app-2 exited (3)"))))
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Equal(t, "unhealthy", rows["custom"]["failure"])
	require.Equal(t, "exited", rows["app"]["failure"])
	var absent *DeployReporter
	absent.ObserveUpFailure(errors.New("container app is unhealthy"))
}

func TestCoordinatorUpdateFailureBoundary(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		cancelled bool
		want      string
	}{
		{"wait", errors.New("container example-app-1 exited (8)"), false, "exited"},
		{"port", errors.New("port already allocated"), false, ""},
		{"cap", errors.New("application not healthy after 1s"), true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var patch map[string]any
			r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			model := &composetypes.Project{Name: "example", Services: composetypes.Services{"app": {Name: "app", Image: "example/app:1"}}}
			r.ConfigureProject(model)
			r.Phase("deploy")
			r.On(api.Resource{ID: "Container example-app-1", Text: api.StatusWaiting, Status: api.Working})
			ctx, cancel := context.WithCancel(WithDeployReporter(t.Context(), r))
			defer cancel()
			c := NewCoordinator(projecttypes.ComposeCommands{Stop: func(context.Context, *composetypes.Project, []string) error { return nil }, Up: func(context.Context, *composetypes.Project, []string, bool, bool, bool, map[string]registry.AuthConfig, time.Duration) error {
				if tc.cancelled {
					cancel()
				}
				return tc.err
			}})
			err := c.UpdateServices(ctx, projecttypes.ComposeServiceUpdate{Project: model, Services: []string{"app"}, Images: projecttypes.ComposeImageOperations{Pull: func(context.Context, string, io.Writer) error { return nil }}, Progress: io.Discard})
			require.ErrorIs(t, err, tc.err)
			r.Flush(true)
			row := serviceRows(t, patch)["app"]
			if tc.want == "" {
				require.NotContains(t, row, "failure")
			} else {
				require.Equal(t, tc.want, row["failure"])
				require.Equal(t, 8, row["exitCode"])
			}
		})
	}
}
