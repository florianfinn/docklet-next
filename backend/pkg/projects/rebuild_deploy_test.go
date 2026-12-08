// Source: docklet-next/docs/design/image-drift-and-rebuild.md
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original Rebuild and deploy proofs for M56 (#817).

package projects

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	composetypes "github.com/compose-spec/compose-go/v2/types"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/registry"
	"github.com/stretchr/testify/require"
	buildtypes "go.getarcane.app/builds/types"
)

type rebuildRecorder struct {
	builds  map[string]buildtypes.BuildRequest
	pulls   []string
	present map[string]bool
	upCalls int
}

func (r *rebuildRecorder) deploy(t *testing.T, options *projecttypes.DeployOptions, defaultPolicy string, buildErr error) error {
	t.Helper()
	model := &composetypes.Project{Name: "example", WorkingDir: t.TempDir(), Services: composetypes.Services{
		// A build service whose own pull_policy would otherwise reuse the present image.
		"app":   {Name: "app", Image: "example.com/app:1", PullPolicy: "never", Build: &composetypes.BuildConfig{Context: "."}},
		"db":    {Name: "db", Image: "example.com/db:16"},
		"cache": {Name: "cache", Image: "example.com/cache:7"},
	}}
	c := NewCoordinator(projecttypes.ComposeCommands{Up: func(context.Context, *composetypes.Project, []string, bool, bool, bool, map[string]registry.AuthConfig, time.Duration) error {
		r.upCalls++
		return nil
	}})
	_, err := c.Deploy(t.Context(), projecttypes.ComposeDeployment{Load: func(context.Context) (*composetypes.Project, error) { return model, nil },
		ResolveImages: func(context.Context) (projecttypes.ComposeImageOperations, error) {
			return projecttypes.ComposeImageOperations{
				Exists: func(_ context.Context, image string) (bool, error) { return r.present[image], nil },
				Pull: func(_ context.Context, image string, _ io.Writer) error {
					r.pulls = append(r.pulls, image)
					r.present[image] = true
					return nil
				},
				Build: func(_ context.Context, request buildtypes.BuildRequest, _ io.Writer, service string) error {
					if buildErr != nil {
						return buildErr
					}
					r.builds[service] = request
					return nil
				},
			}, nil
		}, Progress: io.Discard, Options: options, DefaultPullPolicy: defaultPolicy})
	return err
}

func newRebuildRecorder() *rebuildRecorder {
	return &rebuildRecorder{builds: map[string]buildtypes.BuildRequest{}, present: map[string]bool{"example.com/app:1": true, "example.com/db:16": true}}
}

// B2, B3, B4: an explicit build rebuilds every build service with base images pulled, even
// against its own pull_policy; other services keep a normal deploy's decision.
func TestRebuildAndDeployBuildsEveryBuildServiceWithPull(t *testing.T) {
	r := newRebuildRecorder()
	require.NoError(t, r.deploy(t, &projecttypes.DeployOptions{PullPolicy: "build"}, "missing", nil))
	require.Contains(t, r.builds, "app")
	require.True(t, r.builds["app"].Pull)
	require.Len(t, r.builds, 1)
	require.Equal(t, []string{"example.com/cache:7"}, r.pulls, "only the absent non-build image is pulled")
	require.Equal(t, 1, r.upCalls)
}

// B3: the hub default deploy policy still applies to the non-build services.
func TestRebuildAndDeployKeepsDefaultPolicyForOtherServices(t *testing.T) {
	r := newRebuildRecorder()
	require.NoError(t, r.deploy(t, &projecttypes.DeployOptions{PullPolicy: "build"}, "always", nil))
	slices.Sort(r.pulls)
	require.Equal(t, []string{"example.com/cache:7", "example.com/db:16"}, r.pulls)
	require.True(t, r.builds["app"].Pull)
}

// A normal deploy keeps reusing the present build image and never forces a base pull.
func TestOrdinaryDeployDoesNotRebuild(t *testing.T) {
	r := newRebuildRecorder()
	require.NoError(t, r.deploy(t, &projecttypes.DeployOptions{}, "missing", nil))
	require.Empty(t, r.builds)
}

// B6: a failed build stops the deploy before Compose up changes any container.
func TestRebuildAndDeployBuildFailureStopsBeforeUp(t *testing.T) {
	r := newRebuildRecorder()
	err := r.deploy(t, &projecttypes.DeployOptions{PullPolicy: "build"}, "missing", errors.New("dockerfile: step failed"))
	require.Error(t, err)
	require.Zero(t, r.upCalls)
}

// "build" is an explicit request only; it never becomes a default or service policy.
func TestBuildIsNotADeployDefault(t *testing.T) {
	require.Empty(t, NormalizeDeployPullPolicy(DeployPullPolicyBuild))
}
