// Source: docklet-next/docs/design/image-drift-and-rebuild.md
// Revision: da06a4bc3130a184bfe227c3db8ac4c147f4f053
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original Rebuild and deploy baseline proof for M56 (#817).

package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/stretchr/testify/require"
)

// B6: a rebuild whose build fails changes no container and keeps the baseline usable;
// a deploy that reaches Compose up still invalidates it.
func TestRebuildFailureKeepsBaseline(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: registry.example.com/app:1.0.0\n    build:\n      context: .\n"), 0600))
	f.establishBaseline()
	available := func() bool {
		var row life.Baseline
		require.NoError(t, f.db.First(&row, "target_id = ?", f.project.ID).Error)
		return row.Available
	}
	require.True(t, available())
	before := f.workloads["app"]

	// A direct deploy whose explicit build fails (the fixture wires no build service).
	err := f.service.DeployProject(t.Context(), f.project.ID, user.Actor{ID: "operator"}, &projectDTO.DeployOptions{PullPolicy: "build"})
	require.Error(t, err)
	require.Zero(t, f.deploys)
	require.Equal(t, before, f.workloads["app"])
	require.True(t, available(), "a failed build keeps the baseline usable")

	// A runtime deploy prepares its deploy point first; failing before Compose up marks no effect.
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: registry.example.com/app:9.9.9\n"), 0600))
	failed := runDeployPoint(t, f, activity.RuntimeDeployProject)
	require.Equal(t, activityDTO.StatusFailed, failed.Status)
	require.Zero(t, f.deploys)
	require.True(t, available(), "a failed runtime deploy before Compose up keeps the baseline usable")
	var run life.Run
	require.NoError(t, f.db.First(&run, "id = ?", failed.ID).Error)
	require.False(t, run.HadEffect, "no effect before Compose changes containers")

	f.normalDeploy = true
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: registry.example.com/app:1.0.0\n"), 0600))
	require.NoError(t, f.service.DeployProject(t.Context(), f.project.ID, user.Actor{ID: "operator"}, &projectDTO.DeployOptions{PullPolicy: "never"}))
	require.Equal(t, 1, f.deploys)
	require.False(t, available(), "a deploy that changes containers invalidates the baseline")
}

// The detail read names every build service, sorted, so the Rebuild and deploy confirmation can list them.
func TestProjectDetailNamesBuildServices(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  web:\n    image: registry.example.com/web:1\n    build:\n      context: .\n  db:\n    image: registry.example.com/db:1\n  api:\n    build:\n      context: .\n"), 0600))
	detail, err := f.service.GetProjectDetails(t.Context(), f.project.ID, projectDTO.DetailsOptions{IncludeServiceConfigs: true})
	require.NoError(t, err)
	require.True(t, detail.HasBuildDirective)
	require.Equal(t, []string{"api", "web"}, detail.BuildServices)
}
