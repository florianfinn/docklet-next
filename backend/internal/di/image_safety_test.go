// Source: docklet-next/docs/design/images-updates.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for the helper images that every prune keeps.

package di

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/rustic"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/volumehelper"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
)

func TestPruneKeepsTheHelperImages(t *testing.T) {
	db, err := database.Initialize(t.Context(), sqlitestore.URL(t.TempDir()+"/hub.db"), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	local, err := settings.NewSettingsService(t.Context(), db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = local.Stop(t.Context()) })
	for configured, engine := range map[string]string{"": rustic.DefaultImage, " registry.example.com/engine:1 ": "registry.example.com/engine:1"} {
		references := systemImages(&config.Config{BackupEngineImage: configured}, local)()
		require.Contains(t, references, engine)
		require.Contains(t, references, volumehelper.DefaultToolsImage)
	}
}
