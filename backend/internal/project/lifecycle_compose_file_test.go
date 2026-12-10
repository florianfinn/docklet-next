// Source: docklet-next/issues/406
// Revision: 6e3afa6a78f4f60ffd74858d9a1eaefbb1b73bda
// Retrieved: 2026-11-12
// License: Apache-2.0
// Deviations: Original typed refusal proof for nested COMPOSE_FILE base files; #833 turns it into update and restore proof.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// A base file in a subfolder of the stack root updates and restores in place
// (#833): the root .env stays the interpolation input, relative paths resolve
// from the subfolder, and no Compose file appears in the root.
func TestLifecycleNestedComposeFileBaseUpdatesAndRestores(t *testing.T) {
	f := newLifecycleFixture(t)
	dir := filepath.Join(f.project.Path, "deploy")
	require.NoError(t, os.Mkdir(dir, 0700))
	nested := strings.Replace(lifecycleOriginal, "    env_file: service.env\n", "    env_file: service.env\n    configs: [app]\nconfigs:\n  app:\n    file: ../app.conf\n", 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(nested), 0600))
	require.NoError(t, os.Rename(filepath.Join(f.project.Path, "service.env"), filepath.Join(dir, "service.env")))
	require.NoError(t, os.Remove(filepath.Join(f.project.Path, "compose.yaml")))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "app.conf"), []byte("setting=1\n"), 0600))
	env := "STACK_INPUT=original\nCOMPOSE_FILE=deploy/compose.yaml\n"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte(env), 0600))

	f.establishBaseline()
	updated := f.wait(f.admit(f.intent("version")))
	require.Equal(t, activityDTO.StatusSuccess, updated.Status, updated.Error)
	require.True(t, updated.ImageLifecycle.Verified)
	expected := strings.Replace(nested, "app:1.0.0", "app:1.1.0", 1)
	require.Equal(t, expected, lifecycleFile(t, f, "deploy/compose.yaml"))
	require.NoFileExists(t, filepath.Join(f.project.Path, "compose.yaml"))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(expected+"# undeployed operator edit\n"), 0600))
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	points := lifecyclePoints(t, f)
	require.Len(t, points, 1)
	restore, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: points[0].ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	restored := f.wait(f.admit(restore))
	require.Equal(t, activityDTO.StatusSuccess, restored.Status, restored.Error)
	require.Equal(t, nested, lifecycleFile(t, f, "deploy/compose.yaml"))
	require.Equal(t, env, lifecycleFile(t, f, ".env"))
	require.NoFileExists(t, filepath.Join(f.project.Path, "compose.yaml"))
}

// A missing later COMPOSE_FILE entry keeps the generic snapshot code without effects.
func TestLifecycleMissingComposeFileEntryRefused(t *testing.T) {
	f := newLifecycleFixture(t)
	env := "STACK_INPUT=original\nCOMPOSE_FILE=compose.yaml:deploy/missing.yaml\n"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte(env), 0600))
	_, _, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	lifecycleCode(t, err, "update.snapshot-unavailable")
	intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: strings.Repeat("0", 64)})
	require.Nil(t, intent)
	lifecycleCode(t, err, "update.snapshot-unavailable")
	require.Zero(t, f.pulls)
	require.Zero(t, f.deploys)
	require.Equal(t, lifecycleOriginal, lifecycleFile(t, f, "compose.yaml"))
}

// A peer whose base sits in a subfolder reads as a normal stack and never
// blocks the target's identity.
func TestNestedComposeFilePeerIdentity(t *testing.T) {
	f := newLifecycleFixture(t)
	peerPath := filepath.Join(f.root, "example-peer")
	require.NoError(t, os.MkdirAll(filepath.Join(peerPath, "deploy"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(peerPath, "deploy", "compose.yaml"), []byte("services:\n  app:\n    image: registry.example.com/app:1.0.0\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(peerPath, ".env"), []byte("COMPOSE_FILE=deploy/compose.yaml\n"), 0600))
	peer := &Project{BaseModel: database.BaseModel{ID: uuid.NewString()}, Name: "example-peer", Path: peerPath, DirName: new("example-peer")}
	require.NoError(t, f.db.Create(peer).Error)
	_, found, err := f.service.ResolveRuntimeProjectIdentity(t.Context(), peer.ID, "")
	require.NoError(t, err, "a subfolder base loads from the stack root (#833)")
	require.True(t, found)
	_, found, err = f.service.ResolveRuntimeProjectIdentity(t.Context(), f.project.ID, "")
	require.NoError(t, err)
	require.True(t, found)
}
