// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original connected proof of the stack check install fence (#824).

package project_test

import (
	"context"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/kv"
	"github.com/florianfinn/docklet-next/backend/internal/registry"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/project"
	"github.com/florianfinn/docklet-next/backend/internal/updater"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	"github.com/stretchr/testify/require"
)

func storedApp(t *testing.T, c *project.ConnectedStack) imageupdate.ImageUpdateRecord {
	t.Helper()
	var row imageupdate.ImageUpdateRecord
	require.NoError(t, c.DB().First(&row, "id = ?", "project::"+c.ProjectID()+"::app").Error)
	return row
}

// A real registry-backed stack check captures A and is held at its candidate
// lookup; a real verified stack update installs B; the held check saves late.
// Neither its answer nor the stored row offers B again, and a fresh check
// reports current (#824, break-map row 18).
func TestConnectedStackCheckAfterVerifiedUpdate(t *testing.T) {
	for _, store := range []string{"classic", "containerd"} {
		t.Run(store, func(t *testing.T) { testConnectedStackCheck(t, store) })
	}
}

func testConnectedStackCheck(t *testing.T, store string) {
	c := project.NewConnectedStackForTest(t, store)
	// The updater resolves registry digests through the local daemon client.
	daemon := c.Docker().Client
	resolver := registry.NewContainerRegistryService(c.DB(), func(context.Context) (registry.RegistryDaemonClient, error) { return daemon, nil }, kv.NewKVService(c.DB()), c.Settings())
	checker, err := updater.NewUpdaterService(c.DB(), c.Settings(), c.Docker(), c.Projects(), c.Updates(), resolver, c.Events(), c.Images(), nil, c.Activity(), &config.Config{}, nil, nil, nil)
	require.NoError(t, err)
	// The update's preflight runs the same real check.
	c.Projects().SetLifecycleChecker(checker.CheckProjectUpdates)

	// An earlier check offers B: the stack shows the update.
	first, err := checker.CheckProjectUpdates(t.Context(), c.ProjectID())
	require.NoError(t, err)
	require.True(t, first.HasUpdate, "the registry serves B for the running A: %+v", first.ServiceUpdates["app"].UpdateInfo)
	require.True(t, storedApp(t, c).HasUpdate)

	held, release := c.HoldNextManifest()
	t.Cleanup(release)
	type answer struct {
		info *projectDTO.UpdateInfo
		err  error
	}
	late := make(chan answer, 1)
	go func() {
		info, e := checker.CheckProjectUpdates(t.Context(), c.ProjectID())
		late <- answer{info, e}
	}()
	select {
	case <-held:
	case got := <-late:
		t.Fatalf("the check finished without its candidate lookup: %v %+v", got.err, got.info)
	}

	updated, err := c.InstallCandidate()
	require.NoError(t, err, "the preflight check completes while the old check is held")
	require.Equal(t, activityDTO.StatusSuccess, updated.Status, "%v %+v", updated.Error, updated.ImageLifecycle)
	require.True(t, updated.ImageLifecycle.Verified)
	require.Equal(t, c.NewID, c.Running())
	require.False(t, storedApp(t, c).HasUpdate, "the update acknowledged its candidate")

	release()
	got := <-late
	require.NoError(t, got.err)
	require.Contains(t, got.info.ServiceUpdates, "app")
	require.NotNil(t, got.info.ServiceUpdates["app"].UpdateInfo)
	require.False(t, got.info.ServiceUpdates["app"].UpdateInfo.HasUpdate, "the late check answers with the acknowledged row")
	require.False(t, got.info.HasUpdate)
	row := storedApp(t, c)
	require.False(t, row.HasUpdate, "the late check does not store the installed update again")

	fresh, err := checker.CheckProjectUpdates(t.Context(), c.ProjectID())
	require.NoError(t, err)
	require.NotNil(t, fresh.ServiceUpdates["app"].UpdateInfo)
	require.Empty(t, fresh.ServiceUpdates["app"].UpdateInfo.Error)
	require.Equal(t, "current", fresh.ServiceUpdates["app"].UpdateInfo.State)
	require.False(t, fresh.HasUpdate, "a fresh check observes B and reports current")
	require.False(t, storedApp(t, c).HasUpdate)
}
