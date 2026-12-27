// Source: docklet-next/docs/design/stack-root-layout.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for stacks that share a folder name, with the real schema.

package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	projecttypes "github.com/florianfinn/docklet-next/types/project"
	usertypes "github.com/florianfinn/docklet-next/types/user"
)

func TestStacksWithTheSameFolderNameAreAllRegistered(t *testing.T) {
	d := newDestroySetup(t)
	for _, folder := range []string{"media/app", "games/app"} {
		path := filepath.Join(d.root, folder)
		require.NoError(t, os.MkdirAll(path, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(path, "compose.yaml"), []byte("name: "+filepath.Dir(folder)+"\n"+destroyCompose), 0o600))
	}
	paths := func() (found []string) {
		require.NoError(t, d.svc.db.Model(&Project{}).Where("dir_name = 'app'").Order("path").Pluck("path", &found).Error)
		return found
	}
	require.NoError(t, d.svc.SyncProjectsFromFileSystem(t.Context()))
	require.Equal(t, []string{filepath.Join(d.root, "games/app"), filepath.Join(d.root, "media/app")}, paths())
	var before []string
	require.NoError(t, d.svc.db.Model(&Project{}).Order("path").Pluck("id", &before).Error)

	// Creating the third one needs no other folder name, and a scan changes nothing.
	created, err := d.svc.CreateProject(t.Context(), "app", "services:\n  app:\n    image: registry.example.com/app:1\n", nil, projecttypes.CreateProjectWorkspaceManifest{}, nil, nil, nil, usertypes.Actor{})
	require.NoError(t, err)
	require.Equal(t, filepath.Join(d.root, "app"), created.Path)
	require.NoError(t, d.svc.SyncProjectsFromFileSystem(t.Context()))
	require.Len(t, paths(), 3)
	var kept int64
	require.NoError(t, d.svc.db.Model(&Project{}).Where("id IN ?", before).Count(&kept).Error)
	require.EqualValues(t, 2, kept)
}
