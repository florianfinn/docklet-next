// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original real list/detail producer drift projection coverage.

package project

import (
	"encoding/json"
	"github.com/danielgtaylor/huma/v2"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/pagination"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	dto "github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

func TestImageDriftInventoryProducers(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	p := runtimeIdentityProject(t, svc, root, "drift-id", "drift", driftSource)
	containers := []container.Summary{{ID: "drift-container", Names: []string{"/drift-app-1"}, Image: "registry.example.com/external:2", ImageID: lifecycleOldID, State: container.StateRunning, Labels: map[string]string{"com.docker.compose.project": "drift", "com.docker.compose.service": "app", "com.docker.compose.oneoff": "False", "com.docker.compose.project.working_dir": p.Path, "com.docker.compose.project.config_files": filepath.Join(p.Path, "compose.yaml")}}}
	server := httptest.NewServer(labelFilteredContainersInternal(containers, newProjectRuntimeDockerServer(t, containers).Config.Handler))
	t.Cleanup(server.Close)
	t.Setenv("DOCKER_HOST", dockerHostFromProjectRuntimeServerURL(t, server.URL))
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, server)}
	svc.initChildren(nil, nil)
	record := imageupdate.ImageUpdateRecord{ID: "drift-stale", ProjectID: p.ID, ServiceName: "app", Repository: "registry.example.com/app", Tag: "1.0.0", PolicyKey: imageref.UpdatePolicyKey("registry.example.com/app:1.0.0", nil), UpdateType: imageupdate.UpdateTypeLocal, CheckTime: time.Now()}
	require.NoError(t, svc.db.Create(&record).Error)
	rows, _, err := svc.ListProjects(t.Context(), pagination.QueryParams{Limit: -1})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	detail, err := svc.GetProjectDetails(t.Context(), p.ID, dto.DetailsOptions{IncludeUpdateInfo: true, IncludeRuntimeServices: true, IncludeServiceConfigs: true})
	require.NoError(t, err)
	var spec struct {
		Components struct{ Schemas map[string]*huma.Schema }
	}
	body, err := os.ReadFile("../../../api/openapi.json")
	require.NoError(t, err)
	var encoded any
	require.NoError(t, json.Unmarshal(body, &encoded))
	normalizeNullableSchema(encoded)
	body, err = json.Marshal(encoded)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(body, &spec))
	registry := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	for name, schema := range spec.Components.Schemas {
		registry.Map()[name] = schema
	}
	for _, row := range []dto.Details{rows[0], detail} {
		require.NotNil(t, row.UpdateInfo)
		entry := row.UpdateInfo.ServiceUpdates["app"]
		require.Equal(t, []string{"registry.example.com/external:2"}, entry.RunningImageRefs)
		require.Nil(t, entry.UpdateInfo)
		require.Zero(t, row.UpdateInfo.ImageCount)
		require.Zero(t, row.UpdateInfo.CheckedImageCount)
		body, err := json.Marshal(row.UpdateInfo)
		require.NoError(t, err)
		var value any
		require.NoError(t, json.Unmarshal(body, &value))
		schema := spec.Components.Schemas["ProjectUpdateInfo"]
		require.NotNil(t, schema)
		result := &huma.ValidateResult{}
		huma.Validate(registry, schema, huma.NewPathBuffer(nil, 0), huma.ModeReadFromServer, value, result)
		require.Empty(t, result.Errors)
	}
}

// Huma's validation model represents OpenAPI's [type, null] form as Nullable.
func normalizeNullableSchema(value any) {
	switch node := value.(type) {
	case map[string]any:
		if types, ok := node["type"].([]any); ok {
			for _, kind := range types {
				if kind == "null" {
					node["nullable"] = true
				} else {
					node["type"] = kind
				}
			}
		}
		for _, child := range node {
			normalizeNullableSchema(child)
		}
	case []any:
		for _, child := range node {
			normalizeNullableSchema(child)
		}
	}
}
