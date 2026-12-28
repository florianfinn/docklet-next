// Source: docklet-next/docs/design/image-pulls.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test that a pull asks for the credential of its image, not of its host.

package image

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	"github.com/florianfinn/docklet-next/types/containerregistry"
)

type askedDaemon struct {
	registry.RegistryDaemonClient
	asked *[]string
}

func (d askedDaemon) DistributionInspect(_ context.Context, ref string, _ client.DistributionInspectOptions) (client.DistributionInspectResult, error) {
	*d.asked = append(*d.asked, ref)
	return client.DistributionInspectResult{}, errors.New("denied")
}

func TestPullOptionsAskForTheImage(t *testing.T) {
	db, err := database.Initialize(t.Context(), sqlitestore.URL(t.TempDir()+"/hub.db"), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	var asked []string
	registries := registry.NewContainerRegistryService(db, func(context.Context) (registry.RegistryDaemonClient, error) { return askedDaemon{asked: &asked}, nil }, nil, nil)
	for _, name := range []string{"first", "second"} {
		_, err := registries.CreateRegistry(t.Context(), containerregistry.CreateContainerRegistryRequest{URL: "registry.example.com/" + name, Username: name, Token: uuid.New().String()})
		require.NoError(t, err)
	}
	options, err := (&ImageService{registryService: registries}).PullOptionsWithAuth(t.Context(), "registry.example.com/team/app:1", nil)
	require.NoError(t, err)
	require.NotEmpty(t, options.RegistryAuth)
	require.Equal(t, []string{"registry.example.com/team/app:1", "registry.example.com/team/app:1"}, asked)
}
