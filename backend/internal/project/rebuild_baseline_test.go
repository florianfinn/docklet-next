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

	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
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

	// The fixture wires no build service, so the explicit build fails during image preparation.
	err := f.service.DeployProject(t.Context(), f.project.ID, user.Actor{ID: "operator"}, &projectDTO.DeployOptions{PullPolicy: "build"})
	require.Error(t, err)
	require.Zero(t, f.deploys)
	require.Equal(t, before, f.workloads["app"])
	require.True(t, available(), "a failed build keeps the baseline usable")

	f.normalDeploy = true
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: registry.example.com/app:1.0.0\n"), 0600))
	require.NoError(t, f.service.DeployProject(t.Context(), f.project.ID, user.Actor{ID: "operator"}, &projectDTO.DeployOptions{PullPolicy: "never"}))
	require.Equal(t, 1, f.deploys)
	require.False(t, available(), "a deploy that changes containers invalidates the baseline")
}
