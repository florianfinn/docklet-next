// Source: docklet-next/docs/design/images-updates.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for update records whose stack was removed.

package imageupdate

import (
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
)

func TestCleanupRemovesRecordsOfRemovedStacks(t *testing.T) {
	db, err := database.Initialize(t.Context(), sqlitestore.URL(t.TempDir()+"/hub.db"), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	server := newImageUpdateDiscoveryServerInternal(t, []image.Summary{{ID: "sha256:kept"}}, []container.Summary{})
	t.Cleanup(server.Close)
	svc := NewImageUpdateService(db, nil, nil, &docker.DockerClientService{Client: newImageUpdateTestDockerClientInternal(t, server)}, nil, nil, nil)
	require.NoError(t, db.Exec("INSERT INTO projects(id,name,path,status,created_at) VALUES('stack','stack','/stack','stopped',CURRENT_TIMESTAMP)").Error)
	for _, record := range []ImageUpdateRecord{{ID: "sha256:kept"}, {ID: "present", ProjectID: "stack"}, {ID: "removed", ProjectID: "gone"}} {
		require.NoError(t, db.Create(&record).Error)
	}
	require.NoError(t, svc.CleanupOrphanedRecords(t.Context()))
	var ids []string
	require.NoError(t, db.Model(&ImageUpdateRecord{}).Order("id").Pluck("id", &ids).Error)
	require.Equal(t, []string{"present", "sha256:kept"}, ids)
}
