// Source: docklet-next/docs/design/images-updates.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for the images that a pull refreshes, raw env files and bind sources.

package projects

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/registry"
	"github.com/stretchr/testify/require"

	projecttypes "github.com/florianfinn/docklet-next/types/project"
)

func TestPullRespectsTheServicePolicyAndLocalBuilds(t *testing.T) {
	image := func(source string) []composetypes.ServiceVolumeConfig {
		return []composetypes.ServiceVolumeConfig{{Type: composetypes.VolumeTypeImage, Source: source, Target: "/data"}}
	}
	project := &composetypes.Project{Name: "demo", Services: composetypes.Services{
		"plain":   {Name: "plain", Image: "plain:1", Volumes: image("content:1")},
		"always":  {Name: "always", Image: "always:1", PullPolicy: "always"},
		"local":   {Name: "local", Image: "local:1", PullPolicy: "never", Volumes: image("offline:1")},
		"window":  {Name: "window", Image: "window:1", PullPolicy: "every_12h"},
		"builder": {Name: "builder", Image: "built:1", Build: &composetypes.BuildConfig{Context: ".", Tags: []string{"docker.io/library/tagged:1"}}},
		"sibling": {Name: "sibling", Image: "built:1"},
		"tagged":  {Name: "tagged", Image: "tagged:1"},
		"shared":  {Name: "shared", Image: "mixed:1", PullPolicy: "never"},
		"other":   {Name: "other", Image: "mixed:1"},
	}}
	require.Equal(t, []string{"always:1", "mixed:1", "plain:1", "content:1", "window:1"}, PullableImageRefs(project))
	require.Equal(t, []string{"always:1", "mixed:1", "plain:1", "content:1"}, RedeployImageRefs(project))
	require.ElementsMatch(t, []string{"plain:1", "window:1"}, SelectedImageRefs(project, []string{"plain", "local", "window", "sibling", "tagged", "builder"}))
}

func TestRawEnvFileLoadsAndNeverQuotesItsLines(t *testing.T) {
	dir := t.TempDir()
	compose := filepath.Join(dir, "compose.yaml")
	require.NoError(t, os.WriteFile(compose, []byte("services:\n  app:\n    image: app:1\n    env_file:\n      - path: raw.env\n        format: raw\n"), 0o600))
	write := func(content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "raw.env"), []byte(content), 0o600))
	}
	t.Setenv("TZ", "Etc/UTC")
	write("# comment\nTZ\nUNSET\nPLAIN=a $HOME 'b'\nEMPTY=\nQUOTED=\"x\"\n")
	project, err := LoadComposeProject(t.Context(), compose, "demo", dir, false, nil, nil, nil, false, nil, nil, nil)
	require.NoError(t, err)
	got := map[string]string{}
	for key, value := range project.Services["app"].Environment {
		got[key] = *value
	}
	require.Equal(t, map[string]string{"TZ": "Etc/UTC", "PLAIN": "a $HOME 'b'", "EMPTY": "", "QUOTED": `"x"`}, got)

	write("TWO WORDS=synthetic\n")
	_, err = LoadComposeProject(t.Context(), compose, "demo", dir, false, nil, nil, nil, false, nil, nil, nil)
	require.Error(t, err)
	for ; err != nil; err = unwrapFirst(err) {
		require.NotContains(t, err.Error(), "TWO")
	}
}

func unwrapFirst(err error) error {
	switch wrapped := err.(type) {
	case interface{ Unwrap() error }:
		return wrapped.Unwrap()
	case interface{ Unwrap() []error }:
		return wrapped.Unwrap()[0]
	}
	return nil
}

func TestContainerToHostAcceptsNamesWithLeadingDots(t *testing.T) {
	for name, mapper := range map[string]*PathMapper{
		"prefix": NewPathMapper("/app/data/projects", "/srv/stacks"),
		"mounts": {isNonMatching: true, mounts: []HostMount{{Source: "/srv/stacks", Destination: "/app/data/projects"}}},
	} {
		t.Run(name, func(t *testing.T) {
			for source, want := range map[string]string{
				"/app/data/projects/demo/data/": "/srv/stacks/demo/data",
				"/app/data/projects/demo/data":  "/srv/stacks/demo/data",
				"/app/data/projects/..hidden":   "/srv/stacks/..hidden",
				"/elsewhere/data/":              "/elsewhere/data",
				"/app/data/projects/../x/":      "/app/data/x",
				"/":                             "/",
			} {
				got, _, err := mapper.ContainerToHost(source)
				require.NoError(t, err)
				require.Equal(t, want, got, source)
			}
		})
	}
}

// The operator named a local image that is not built yet; the running service must not stop for it.
func TestServiceUpdateChecksLocalImagesBeforeTheStop(t *testing.T) {
	unknown := errors.New("no answer")
	for _, answer := range []error{os.ErrNotExist, nil, unknown} {
		exists := answer == nil
		var calls []string
		c := NewCoordinator(projecttypes.ComposeCommands{
			Stop: func(context.Context, *composetypes.Project, []string) error {
				calls = append(calls, "stop")
				return nil
			},
			Up: func(context.Context, *composetypes.Project, []string, bool, bool, bool, map[string]registry.AuthConfig, time.Duration) error {
				calls = append(calls, "up")
				return nil
			},
		})
		err := c.UpdateServices(t.Context(), projecttypes.ComposeServiceUpdate{
			Project: &composetypes.Project{Name: "stack", Services: composetypes.Services{
				"app":   {Name: "app", Image: "local/app:2", PullPolicy: "never"},
				"other": {Name: "other", Image: "local/other:1", PullPolicy: "never"},
			}},
			Services: []string{"app"},
			Images: projecttypes.ComposeImageOperations{
				Exists: func(_ context.Context, image string) (bool, error) {
					require.Equal(t, "local/app:2", image)
					if errors.Is(answer, unknown) {
						return false, unknown // Not known is no reason to refuse.
					}
					return exists, nil
				},
			},
			RestoreBeforeMutation: func(context.Context) { calls = append(calls, "restore") },
			Progress:              io.Discard,
		})
		if exists || errors.Is(answer, unknown) {
			require.NoError(t, err)
			require.Equal(t, []string{"stop", "up"}, calls)
			continue
		}
		require.ErrorContains(t, err, "local/app:2 is not available locally")
		require.Equal(t, []string{"restore"}, calls)
	}
}
