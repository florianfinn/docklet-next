// Source: docklet-next/issues/880
// Revision: f3f48a1f9afb71beebd8b9efbd164dc03f4600d9
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 ambiguity and flat layout tests.

package listing

import (
	"testing"

	"github.com/docker/compose/v5/pkg/api"
	"github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

func hintLabels(dir, name string) map[string]string {
	return map[string]string{api.WorkingDirLabel: dir, api.ProjectLabel: name}
}

func TestDifferingComposeProjectNameRejectsAmbiguousIdentity(t *testing.T) {
	const root = "/srv/projects/example"
	const base = root + "/repo"
	stack := project.Record{ID: "stack", Name: "example", Path: root}
	observed := hintLabels(base, "repo")
	t.Run("another registered owner", func(t *testing.T) {
		registered := []project.Record{
			stack,
			{ID: "peer", Name: "different-display-name", ComposeProjectName: new("repo")},
		}
		require.Nil(t, DifferingComposeProjectName(stack, base, []map[string]string{observed}, registered))
	})
	t.Run("two names", func(t *testing.T) {
		require.Nil(t, DifferingComposeProjectName(stack, base, []map[string]string{observed, hintLabels(base, "other")}, nil))
	})
	t.Run("exact selected directory with replicas", func(t *testing.T) {
		labels := []map[string]string{observed, hintLabels(base+"/.", "repo"), hintLabels(root, "unrelated"), hintLabels("", "unknown"), hintLabels(base, "example"), hintLabels(base, "")}
		require.Equal(t, &project.ComposeProjectHint{Observed: "repo", Stored: "example"}, DifferingComposeProjectName(stack, base, labels, nil))
		require.Nil(t, DifferingComposeProjectName(stack, base, labels[2:], nil))
		require.Nil(t, DifferingComposeProjectName(stack, base, []map[string]string{hintLabels(base, "REPO")}, nil))
	})
}

func TestDifferingComposeProjectNameSkipsFlatLayoutWithoutChangingAttribution(t *testing.T) {
	const root = "/srv/projects/example"
	stack := project.Record{ID: "stack", Name: "example", Path: root}
	labels := hintLabels(root, "manual")
	require.Nil(t, DifferingComposeProjectName(stack, root, []map[string]string{labels}, nil))
	summaries := []container.Summary{{ID: "compose-container", Labels: labels}}
	require.Equal(t, summaries, ProjectContainers(stack, GroupComposeContainersByProject(summaries)))
	require.Empty(t, ProjectContainers(stack, GroupComposeContainersByProject([]container.Summary{
		{ID: "nested-container", Labels: hintLabels(root+"/repo", "repo")},
	})))
}
