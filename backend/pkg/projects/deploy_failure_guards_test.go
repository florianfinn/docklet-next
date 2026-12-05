// Source: docklet-next/issues/764
// Revision: 99e6556a0396a3d3a1603304a609c2d3e82c6371
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original negative wait projection and coordinator cap coverage.

package projects

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/registry"
	"github.com/stretchr/testify/require"
)

func TestDeployTimeoutOnlyWaitingRows(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	model := &composetypes.Project{Name: "example", Services: composetypes.Services{}}
	for _, name := range []string{"waiting", "healthy", "completed", "never"} {
		model.Services[name] = composetypes.ServiceConfig{Name: name}
	}
	r.ConfigureProject(model)
	r.Phase("deploy")
	r.On(api.Resource{ID: "Container example-waiting-1", Text: api.StatusWaiting, Status: api.Working}, api.Resource{ID: "Container example-healthy-1", Text: api.StatusHealthy, Status: api.Done}, api.Resource{ID: "Container example-completed-1", Text: api.StatusExited, Status: api.Done})
	r.ObserveUpFailure(errors.New("application not healthy after 1s"))
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Equal(t, "timeout", rows["waiting"]["failure"])
	for _, name := range []string{"healthy", "completed", "never"} {
		require.NotContains(t, rows[name], "failure", name)
	}
}

func TestDeployFailureAmbiguousAndUnconfiguredNames(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.ObserveUpFailure(errors.New("container unbound is unhealthy"))
	require.Empty(t, r.failures)
	r.ConfigureProject(&composetypes.Project{Name: "example", Services: composetypes.Services{"a": {Name: "a", ContainerName: "duplicate"}, "b": {Name: "b", ContainerName: "duplicate"}}})
	r.ObserveUpFailure(errors.New("container duplicate is unhealthy"))
	r.Flush(true)
	for _, row := range serviceRows(t, patch) {
		require.NotContains(t, row, "failure")
	}
}

func TestCoordinatorDeployIgnoresOwnCap(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	ctx, cancel := context.WithCancel(WithDeployReporter(t.Context(), r))
	defer cancel()
	c := NewCoordinator(projecttypes.ComposeCommands{Up: func(context.Context, *composetypes.Project, []string, bool, bool, bool, map[string]registry.AuthConfig, time.Duration) error {
		r.On(api.Resource{ID: "Container example-app-1", Text: api.StatusWaiting, Status: api.Working})
		cancel()
		return errors.New("application not healthy after 1s")
	}})
	_, err := c.Deploy(ctx, projecttypes.ComposeDeployment{Load: func(context.Context) (*composetypes.Project, error) {
		return &composetypes.Project{Name: "example", Services: composetypes.Services{"app": {Name: "app", Image: "example/app:1"}}}, nil
	}, ResolveImages: func(context.Context) (projecttypes.ComposeImageOperations, error) {
		return projecttypes.ComposeImageOperations{Exists: func(context.Context, string) (bool, error) { return true, nil }}, nil
	}, Progress: io.Discard, Options: &projecttypes.DeployOptions{PullPolicy: "never"}})
	require.Error(t, err)
	r.Flush(true)
	require.NotContains(t, serviceRows(t, patch)["app"], "failure")
}
