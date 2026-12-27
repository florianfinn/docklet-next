// Source: docklet-next/issues/825
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Redeploy pull policy and historical restore-point regression tests.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/project"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/stretchr/testify/require"
)

func TestRedeployPullPolicies(t *testing.T) {
	for _, policy := range []string{"never", " NEVER ", "default", "always", "build"} {
		t.Run(policy, func(t *testing.T) {
			f := newLifecycleFixture(t)
			f.establishBaseline()
			f.normalDeploy = true
			command := deployPointCommand(f, activity.RuntimeRedeployProject)
			command.Options.Deploy = &dto.DeployOptions{PullPolicy: policy}
			if policy == "default" {
				command.Options.Deploy = nil
			}
			admitted, err := f.runtime.Admit(t.Context(), command)
			require.NoError(t, err)
			out := f.wait(admitted)
			require.Equal(t, activityDTO.StatusSuccess, out.Status)
			f.mu.Lock()
			pulls := f.pulls
			f.mu.Unlock()
			if policy == "never" || policy == " NEVER " {
				require.Zero(t, pulls)
			} else {
				require.Positive(t, pulls)
			}
			require.NotNil(t, out.ImageLifecycle)
			require.NotEmpty(t, out.ImageLifecycle.RestorePointID)
			_, saved, err := f.service.lifecycleStore().Point(t.Context(), out.ImageLifecycle.RestorePointID)
			require.NoError(t, err)
			require.Equal(t, lifecycleOldID, saved.Services["app"].ImageID)
		})
	}
}

func TestRedeployNeverMissingLocal(t *testing.T) {
	f := newLifecycleFixture(t)
	f.normalDeploy = true
	f.mu.Lock()
	f.tags = map[string]string{}
	f.mu.Unlock()
	err := f.service.RedeployProject(t.Context(), f.project.ID, user.Actor{ID: "operator"}, &dto.DeployOptions{PullPolicy: "never"})
	require.Error(t, err)
	f.mu.Lock()
	defer f.mu.Unlock()
	require.Zero(t, f.pulls)
	require.Zero(t, f.deploys)
}

// The policy of a service counts without a request policy, too. A due refresh window is pulled once,
// by the deploy.
func TestRedeployFollowsThePolicyOfTheService(t *testing.T) {
	for policy, want := range map[string]int{"never": 0, "daily": 1} {
		t.Run(policy, func(t *testing.T) {
			f := newLifecycleFixture(t)
			f.normalDeploy = true
			file := filepath.Join(f.project.Path, "compose.yaml")
			content, err := os.ReadFile(file)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(file, []byte(strings.Replace(string(content), "    image:", "    pull_policy: "+policy+"\n    image:", 1)), 0o600))
			require.NoError(t, f.service.RedeployProject(t.Context(), f.project.ID, user.Actor{ID: "operator"}, nil))
			f.mu.Lock()
			defer f.mu.Unlock()
			require.Equal(t, want, f.pulls)
			require.Equal(t, 1, f.deploys)
		})
	}
}
