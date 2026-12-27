// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original real list/detail producer drift projection coverage.

package project

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/danielgtaylor/huma/v2"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

func TestImageDriftAttributionParity(t *testing.T) {
	for _, scenario := range []string{"single", "shared-name", "shared-directory", "ambiguous-directory"} {
		t.Run(scenario, func(t *testing.T) {
			svc, root := runtimeIdentityFixture(t)
			p := runtimeIdentityProject(t, svc, root, "drift-id", "drift", driftSource)
			containers := []container.Summary{{ID: "drift-container", Image: "registry.example.com/external:2", State: container.StateRunning, Labels: map[string]string{"com.docker.compose.project": "drift", "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": p.Path}}}
			wantDrift := scenario == "single"
			switch scenario {
			case "shared-name":
				peer := runtimeIdentityProject(t, svc, root, "a-owner", "peer", driftSource)
				require.NoError(t, svc.db.Model(peer).Update("compose_project_name", "drift").Error)
			case "shared-directory":
				peer := runtimeIdentityProject(t, svc, root, "a-owner", "peer", driftSource)
				require.NoError(t, svc.db.Model(peer).Updates(map[string]any{"compose_project_name": "external"}).Error)
				containers[0].Labels["com.docker.compose.project"] = "external"
			case "ambiguous-directory":
				containers[0].Labels["com.docker.compose.project"] = "external-one"
				second := containers[0]
				second.ID = "second-container"
				second.Labels = map[string]string{"com.docker.compose.project": "external-two", "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": p.Path}
				containers = append(containers, second)
			}
			server := httptest.NewServer(labelFilteredContainersInternal(containers, newProjectRuntimeDockerServer(t, containers).Config.Handler))
			t.Cleanup(server.Close)
			svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, server)}
			svc.initChildren(nil, nil)
			// Keep saved identities fixed while testing container ownership, independently of label discovery.
			ctx := projects.WithComposeContainerLabels(t.Context(), func(context.Context) ([]map[string]string, error) { return nil, nil })
			members, err := svc.projectContainers(ctx, *p, containers)
			require.NoError(t, err)
			require.Equal(t, wantDrift, len(members) > 0)
			model, _, err := svc.loadComposeProjectForProject(ctx, p, nil)
			require.NoError(t, err)
			drift, err := svc.imageDrift(ctx, p, model)
			require.NoError(t, err)
			require.Equal(t, wantDrift, len(drift) > 0)
			err = svc.requireImageDriftAccepted(ctx, p.ID, nil, nil, "")
			if wantDrift {
				lifecycleCode(t, err, "compose.image-drift")
			} else {
				require.NoError(t, err)
			}
			rows, _, err := svc.ListProjects(ctx, pagination.QueryParams{Limit: -1})
			require.NoError(t, err)
			found := false
			for _, row := range rows {
				if row.ID != p.ID {
					continue
				}
				found = true
				require.NotNil(t, row.UpdateInfo)
				require.Equal(t, wantDrift, len(row.UpdateInfo.ServiceUpdates["app"].RunningImageRefs) > 0)
			}
			require.True(t, found)
		})
	}
}

func TestImageDriftRequestObservationShared(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	var items []container.Summary
	for i := 0; i < 4; i++ {
		name := fmt.Sprintf("stack-%d", i)
		p := runtimeIdentityProject(t, svc, root, name, name, driftSource)
		items = append(items, container.Summary{ID: name, Image: "registry.example.com/external:2", Labels: map[string]string{"com.docker.compose.project": name, "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": p.Path}})
	}
	var calls atomic.Int32
	base := labelFilteredContainersInternal(items, newProjectRuntimeDockerServer(t, items).Config.Handler)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			if strings.Contains(r.URL.Query().Get("filters"), "com.docker.compose.project\"") {
				calls.Add(1)
			}
		}
		base.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, server)}
	svc.initChildren(nil, nil)
	var ownerReads atomic.Int32
	require.NoError(t, svc.db.Callback().Query().Before("gorm:query").Register("count_drift_owners", func(tx *gorm.DB) {
		if tx.Statement.Table == "projects" && strings.Join(tx.Statement.Selects, ",") == "id,name,path,compose_project_name,created_at" {
			ownerReads.Add(1)
		}
	}))
	ctx := svc.composeInputContext(t.Context())
	// Drift shares one fresh observation across the request, separate from attribution.
	require.NoError(t, requireRecordedAttribution(ctx))
	for _, item := range items {
		p, err := svc.GetProjectFromDatabaseByID(ctx, item.ID)
		require.NoError(t, err)
		model, _, err := svc.loadComposeProjectForProject(ctx, p, nil)
		require.NoError(t, err)
		drift, err := svc.imageDrift(ctx, p, model)
		require.NoError(t, err)
		require.NotEmpty(t, drift)
	}
	require.EqualValues(t, 1, calls.Load())
	require.EqualValues(t, 1, ownerReads.Load())
}

// #855: the inventory says when a drifted service's definition image is missing and buildable.
func TestImageDriftDefinitionBuildHint(t *testing.T) {
	for _, tc := range []struct {
		name, source  string
		present, want bool
	}{
		{"missing with build", "services:\n  app:\n    image: ${DRIFT_IMAGE:-app:latest}\n    build: .\n", false, true},
		{"present with build", "services:\n  app:\n    image: ${DRIFT_IMAGE:-app:latest}\n    build: .\n", true, false},
		{"missing without build", "services:\n  app:\n    image: ${DRIFT_IMAGE:-app:latest}\n", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, root := runtimeIdentityFixture(t)
			p := runtimeIdentityProject(t, svc, root, "build-id", "build", tc.source)
			containers := []container.Summary{{ID: "build-container", Names: []string{"/build-app-1"}, Image: "registry.example.com/external:2", ImageID: lifecycleOldID, State: container.StateRunning, Labels: map[string]string{"com.docker.compose.project": "build", "com.docker.compose.service": "app", "com.docker.compose.oneoff": "False", "com.docker.compose.project.working_dir": p.Path, "com.docker.compose.project.config_files": filepath.Join(p.Path, "compose.yaml")}}}
			var inspected atomic.Int32
			next := labelFilteredContainersInternal(containers, newProjectRuntimeDockerServer(t, containers).Config.Handler)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "/images/") && strings.HasSuffix(r.URL.Path, "/json") {
					inspected.Add(1)
					if tc.present {
						w.Header().Set("Content-Type", "application/json")
						_, _ = fmt.Fprint(w, `{"Id":"sha256:`+strings.Repeat("a", 64)+`"}`)
						return
					}
				}
				next.ServeHTTP(w, r)
			}))
			t.Cleanup(server.Close)
			t.Setenv("DOCKER_HOST", dockerHostFromProjectRuntimeServerURL(t, server.URL))
			svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, server)}
			svc.initChildren(nil, nil)
			detail, err := svc.GetProjectDetails(t.Context(), p.ID, dto.DetailsOptions{IncludeUpdateInfo: true, IncludeRuntimeServices: true, IncludeServiceConfigs: true})
			require.NoError(t, err)
			require.NotNil(t, detail.UpdateInfo)
			entry := detail.UpdateInfo.ServiceUpdates["app"]
			require.Equal(t, []string{"registry.example.com/external:2"}, entry.RunningImageRefs)
			require.Equal(t, tc.want, entry.DefinitionBuildHint)
			if strings.Contains(tc.source, "build:") {
				require.Positive(t, inspected.Load(), "the producer inspects the definition image")
			}
		})
	}
}
