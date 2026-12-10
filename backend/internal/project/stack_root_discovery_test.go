// Source: docklet-next/issues/833
// Revision: f295fb4032f8521466d00f59cd9523842fccc28b
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original discovery tests for a stack root with Compose in a subfolder.

package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/stretchr/testify/require"
)

func syncedPaths(t *testing.T, svc *ProjectService) []string {
	t.Helper()
	require.NoError(t, svc.SyncProjectsFromFileSystem(t.Context()))
	items, err := svc.ListAllProjects(t.Context())
	require.NoError(t, err)
	paths := make([]string, 0, len(items))
	for _, item := range items {
		paths = append(paths, item.Path)
	}
	return paths
}

// A root selecting repo/docker-compose.yml is one stack; grouping folders still
// yield one stack per child, and a .env without COMPOSE_FILE makes no stack.
// An earlier registration of the covered subfolder leaves the inventory without
// any file change once the root is registered.
func TestStackRootDiscoveryAndCoveredSubfolder(t *testing.T) {
	db := setupProjectTestDB(t)
	ctx := t.Context()
	settingsService, err := newSettingsServiceForTest(t, ctx, db)
	require.NoError(t, err)
	projectsRoot := t.TempDir()
	require.NoError(t, settingsService.SetStringSetting(ctx, "projectsDirectory", projectsRoot))
	svc := NewProjectService(db, settingsService, nil, nil, nil, nil, nil, config.Load(), nil, nil)

	root := filepath.Join(projectsRoot, "example")
	inner := createComposeProjectDir(t, projectsRoot, filepath.Join("example", "repo"))
	group := filepath.Join(projectsRoot, "games")
	first := createComposeProjectDir(t, projectsRoot, filepath.Join("games", "first"))
	second := createComposeProjectDir(t, projectsRoot, filepath.Join("games", "second"))
	require.NoError(t, os.WriteFile(filepath.Join(group, ".env"), []byte("TZ=UTC\n"), 0o600))

	// Before the root selects it, the subfolder is its own stack.
	require.ElementsMatch(t, []string{inner, first, second}, syncedPaths(t, svc))
	compose, err := os.ReadFile(filepath.Join(inner, "compose.yaml"))
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("COMPOSE_FILE=repo/compose.yaml\n"), 0o600))
	require.ElementsMatch(t, []string{root, first, second}, syncedPaths(t, svc))
	after, err := os.ReadFile(filepath.Join(inner, "compose.yaml"))
	require.NoError(t, err)
	require.Equal(t, compose, after, "cleanup removes only the record")
	require.ElementsMatch(t, []string{root, first, second}, syncedPaths(t, svc), "idempotent across passes")

	// Without the selection the root is no stack and the subfolder returns.
	require.NoError(t, os.Remove(filepath.Join(root, ".env")))
	require.ElementsMatch(t, []string{inner, first, second}, syncedPaths(t, svc))
}
