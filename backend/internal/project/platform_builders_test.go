// Source: docklet-next/issues/647
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original proofs that production runtime-service builders carry the container platform.

package project

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/project/children/listing"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

// The dashboard pending count builds runtime services for tracked projects and
// reads discovered projects' container summaries directly; an amd64 update on a
// shared index counts only for amd64 containers on both paths.
func TestPendingCountBuildersCarryContainerPlatform(t *testing.T) {
	for _, tc := range []struct {
		arch string
		want int
	}{{"arm64", 0}, {"amd64", 2}} {
		t.Run(tc.arch, func(t *testing.T) {
			db := setupProjectTestDB(t)
			settingsService, err := newSettingsServiceForTest(t, t.Context(), db)
			require.NoError(t, err)
			require.NoError(t, db.Create(&Project{Name: "tracked", Path: "tracked", ImageRefsJSON: `["app:latest"]`}).Error)
			index := "sha256:" + strings.Repeat("d", 64)
			require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: index, ImageID: index, Repository: "docker.io/library/app", Tag: "latest", CheckTime: time.Now().UTC(), HasUpdate: true, UpdateType: "digest", Platform: new("native-v1:containerd:linux/amd64"), CurrentDigest: new("sha256:" + strings.Repeat("a", 64)), LatestDigest: new("sha256:" + strings.Repeat("b", 64))}).Error)
			service := &ProjectService{db: db, settingsService: settingsService, imageService: image.NewImageService(db, nil, nil, nil, nil, nil, nil, nil)}
			service.initChildren(nil, nil)
			containers := []container.Summary{
				{ID: "tracked-1", Image: "app:latest", ImageID: index, ImageManifestDescriptor: platformDescriptor(tc.arch), Labels: map[string]string{"com.docker.compose.project": "tracked", "com.docker.compose.service": "web"}},
				{ID: "discovered-1", Image: "app:latest", ImageID: index, ImageManifestDescriptor: platformDescriptor(tc.arch), Labels: map[string]string{"com.docker.compose.project": "elsewhere", "com.docker.compose.service": "web"}},
			}
			count, err := service.CountProjectsWithPendingUpdates(t.Context(), containers)
			require.NoError(t, err)
			require.Equal(t, tc.want, count)
		})
	}
}

// List rows and the labelled-container fallback build services through
// RuntimeServiceFromContainer.
func TestRuntimeServiceFromContainerCarriesDescriptor(t *testing.T) {
	descriptor := platformDescriptor("arm64")
	got := listing.RuntimeServiceFromContainer("selfhst", container.Summary{ID: "web-1", Image: "app:latest", ImageManifestDescriptor: descriptor, Labels: map[string]string{"com.docker.compose.service": "web"}}, projects.ArcaneComposeMetadata{}, "", nil)
	require.Same(t, descriptor, got.ImageManifestDescriptor)
}

// Project details build runtime services from Compose ps plus one container
// listing; the listing's descriptor must reach the service.
func TestComposeServicesCarryDescriptor(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	row := runtimeIdentityProject(t, svc, root, "platform", "platform", "name: platform\nservices:\n  app:\n    image: alpine:3.22\n")
	ctx := projects.WithComposeContainerLabels(t.Context(), func(context.Context) ([]map[string]string, error) { return nil, nil })
	model, composePath, err := svc.loadComposeProjectForProject(ctx, row, nil)
	require.NoError(t, err)
	labels := map[string]string{"com.docker.compose.project": "platform", "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": row.Path, "com.docker.compose.project.config_files": filepath.Join(row.Path, "compose.yaml"), "com.docker.compose.container-number": "1", "com.docker.compose.oneoff": "False"}
	server := newProjectRuntimeDockerServer(t, []container.Summary{{ID: "app-1", Names: []string{"/platform-app-1"}, Image: "alpine:3.22", ImageID: "sha256:" + strings.Repeat("d", 64), State: container.StateCreated, Labels: labels, ImageManifestDescriptor: platformDescriptor("arm64")}})
	t.Setenv("DOCKER_HOST", dockerHostFromProjectRuntimeServerURL(t, server.URL))
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, server)}
	svc.initChildren(nil, nil)
	services, err := svc.details.ComposeServices(ctx, model, composePath, root, false, "selfhst", "")
	require.NoError(t, err)
	require.Len(t, services, 1)
	require.Equal(t, "app-1", services[0].ContainerID)
	require.NotNil(t, services[0].ImageManifestDescriptor)
	require.Equal(t, "arm64", services[0].ImageManifestDescriptor.Platform.Architecture)
}
