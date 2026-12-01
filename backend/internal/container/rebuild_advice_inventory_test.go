// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original rebuild advice regressions through the real inventory producers.

package container

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/project"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	"github.com/florianfinn/docklet-next/backend/pkg/pagination"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	"github.com/florianfinn/docklet-next/types/features"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	vulnerabilitytypes "github.com/florianfinn/docklet-next/types/vulnerability"
	dockercontainer "github.com/moby/moby/api/types/container"
	dockerimage "github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

type adviceInventory struct {
	db         *database.DB
	docker     *docker.DockerClientService
	containers []dockercontainer.Summary
}

// newAdviceInventory models a rebuilt local image: the tag moved to sha256:new
// (not scanned yet) while c-old still runs the scanned sha256:old.
func newAdviceInventory(t *testing.T) *adviceInventory {
	t.Helper()
	db, err := database.InitializeHub(t.Context(), sqlitestore.URL(filepath.Join(t.TempDir(), "advice.db")), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	f := &adviceInventory{db: db, containers: []dockercontainer.Summary{
		{ID: "c-old", Names: []string{"/old"}, Image: "demo-app:latest", ImageID: "sha256:old", State: "running", Labels: map[string]string{"com.docker.compose.project": "demo", "com.docker.compose.service": "app"}},
		{ID: "c-new", Names: []string{"/new"}, Image: "demo-app:latest", ImageID: "sha256:new", State: "running", Labels: map[string]string{}},
	}}
	images := []dockerimage.Summary{{ID: "sha256:new", RepoTags: []string{"demo-app:latest"}, Created: 1764000000}, {ID: "sha256:old", RepoTags: []string{}, Created: 1763000000}}
	checked := time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
	for _, id := range []string{"old", "new"} {
		require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: "sha256:" + id, ImageID: "sha256:" + id, Repository: "demo-app", Tag: "latest", UpdateType: imageupdate.UpdateTypeLocal, CheckTime: checked}).Error)
		require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: "container::c-" + id, ContainerID: "c-" + id, ImageID: "sha256:" + id, PolicyKey: imageref.UpdatePolicyKey("demo-app:latest", f.containers[0].Labels), Repository: "docker.io/library/demo-app", Tag: "latest", UpdateType: imageupdate.UpdateTypeLocal, CheckTime: checked}).Error)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/containers/json"):
			_ = json.NewEncoder(w).Encode(f.containers)
		case strings.HasSuffix(path, "/images/json"):
			_ = json.NewEncoder(w).Encode(images)
		case strings.Contains(path, "/images/") && strings.HasSuffix(path, "/json"):
			_ = json.NewEncoder(w).Encode(dockerimage.InspectResponse{ID: "sha256:old", Created: "2026-11-13T00:00:00Z"})
		case strings.Contains(path, "/containers/") && strings.HasSuffix(path, "/json"):
			id := strings.TrimSuffix(path[strings.LastIndex(path, "/containers/")+len("/containers/"):], "/json")
			for _, c := range f.containers {
				if c.ID == id {
					_ = json.NewEncoder(w).Encode(dockercontainer.InspectResponse{ID: c.ID, Name: c.Names[0], Image: c.ImageID, Config: &dockercontainer.Config{Image: c.Image, Labels: c.Labels}, State: &dockercontainer.State{Status: c.State}})
					return
				}
			}
			http.NotFound(w, r)
		case strings.HasSuffix(path, "/networks"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(path, "/volumes"):
			_, _ = w.Write([]byte(`{"Volumes":[],"Warnings":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { server.CloseClientConnections(); server.Close() })
	cli, err := client.New(client.WithHost(server.URL), client.WithAPIVersion("1.41"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	f.docker = docker.NewDockerClientService(t.Context(), nil, nil, nil).WithClient(cli)
	return f
}

func (f *adviceInventory) services(read func(context.Context, []string) (map[string]query.RebuildEvidence, error)) (*image.ImageService, *ContainerService) {
	images := image.NewImageService(f.db, f.docker, nil, nil, nil, nil, nil, nil).WithRebuildAdviceReaders(read, nil)
	containers := NewContainerService(nil, f.docker, images, nil, nil)
	containers.rebuildCompose = func(_ context.Context, labels map[string]string, _ string) *imagetypes.RebuildCompose {
		return &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeImage, Project: labels["com.docker.compose.project"], Service: labels["com.docker.compose.service"]}
	}
	return images, containers
}

func scannedOld(context.Context, []string) (map[string]query.RebuildEvidence, error) {
	return map[string]query.RebuildEvidence{"sha256:old": {Count: 2, HighestSeverity: "CRITICAL", CompletedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}}, nil
}

func TestRebuildAdviceFollowsTheRunningImageAfterATagMove(t *testing.T) {
	f := newAdviceInventory(t)
	images, containers := f.services(scannedOld)

	rows, _, err := images.ListImagesPaginated(t.Context(), pagination.QueryParams{Limit: -1})
	require.NoError(t, err)
	byID := map[string]*bool{}
	for _, row := range rows {
		has := row.UpdateInfo != nil && row.UpdateInfo.RebuildAdvice != nil
		byID[row.ID] = &has
	}
	require.NotNil(t, byID["sha256:new"])
	require.False(t, *byID["sha256:new"], "the rebuilt image is not scanned yet")
	require.NotNil(t, byID["sha256:old"])
	require.True(t, *byID["sha256:old"], "the scanned image keeps its advice")

	listed, err := containers.ListContainersPaginated(t.Context(), pagination.QueryParams{Limit: -1, Filters: map[string]string{}}, true, true, true, "")
	require.NoError(t, err)
	for _, item := range listed.Items {
		require.NotNil(t, item.UpdateInfo, item.ID)
		require.Equal(t, "local", item.UpdateInfo.State, item.ID)
		require.Equal(t, item.ID == "c-old", item.UpdateInfo.RebuildAdvice != nil, "advice follows the running image ID: %s", item.ID)
		if item.UpdateInfo.RebuildAdvice != nil {
			require.Nil(t, item.UpdateInfo.RebuildAdvice.Compose, "list rows carry no Compose mapping")
		}
	}
	details, err := containers.GetContainerDetails(t.Context(), "c-old")
	require.NoError(t, err)
	require.NotNil(t, details.UpdateInfo.RebuildAdvice)
	require.Equal(t, 2, details.UpdateInfo.RebuildAdvice.FindingCount)
	require.NotNil(t, details.UpdateInfo.RebuildAdvice.ImageCreated, "details read the image creation time")
	require.Equal(t, &imagetypes.RebuildCompose{Source: "image", Project: "demo", Service: "app"}, details.UpdateInfo.RebuildAdvice.Compose, "details map the Compose service")
	details, err = containers.GetContainerDetails(t.Context(), "c-new")
	require.NoError(t, err)
	require.Nil(t, details.UpdateInfo.RebuildAdvice)
}

func TestRebuildAdviceFailureLeavesInventoryIntact(t *testing.T) {
	f := newAdviceInventory(t)
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	images, containers := f.services(func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		return nil, errors.New("open /srv/private/scan.db: database is locked")
	})
	rows, _, err := images.ListImagesPaginated(t.Context(), pagination.QueryParams{Limit: -1})
	require.NoError(t, err)
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	require.ElementsMatch(t, []string{"sha256:old", "sha256:new"}, ids)
	for _, row := range rows {
		require.NotNil(t, row.UpdateInfo, row.ID)
		require.Equal(t, "local", row.UpdateInfo.State, "image %s keeps its base state", row.ID)
		require.Nil(t, row.UpdateInfo.RebuildAdvice, "image %s carries no advice after a failed evidence read", row.ID)
	}
	listed, err := containers.ListContainersPaginated(t.Context(), pagination.QueryParams{Limit: -1, Filters: map[string]string{}}, true, true, true, "")
	require.NoError(t, err)
	require.Len(t, listed.Items, 2)
	for _, item := range listed.Items {
		require.Equal(t, "local", item.UpdateInfo.State)
		require.Nil(t, item.UpdateInfo.RebuildAdvice)
	}
	details, err := containers.GetContainerDetails(t.Context(), "c-old")
	require.NoError(t, err, "container details survive a failing evidence read")
	require.Equal(t, "local", details.UpdateInfo.State)
	require.Nil(t, details.UpdateInfo.RebuildAdvice)
	require.Contains(t, logs.String(), "rebuild advice unavailable")
	require.NotContains(t, logs.String(), "/srv/private", "the failure log carries no dynamic error text")
}

// Container details map a managed build stack through the real project resolver: the
// project row and the image references its own model recorded.
func TestContainerDetailsMapTheManagedBuildStack(t *testing.T) {
	f := newAdviceInventory(t)
	ctx := t.Context()
	settingsService, err := settings.NewSettingsService(ctx, f.db)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, settingsService.Stop(context.WithoutCancel(ctx))) })
	root := filepath.Join(t.TempDir(), "projects")
	stack := filepath.Join(root, "demo")
	require.NoError(t, os.MkdirAll(stack, 0o755))
	require.NoError(t, settingsService.SetStringSetting(ctx, "projectsDirectory", root))
	require.NoError(t, os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte("services:\n  app:\n    build: .\n    image: demo-app:latest\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(stack, "Dockerfile"), []byte("FROM scratch\n"), 0o600))
	dirName := "demo"
	require.NoError(t, f.db.Create(&project.Project{ID: "demo-id", Name: "demo", DirName: &dirName, Path: stack, Status: project.ProjectStatusRunning}).Error)
	projects := project.NewProjectService(f.db, settingsService, nil, nil, nil, nil, nil, &config.Config{ProjectsDirectory: root}, nil, nil)
	_, err = projects.BackfillProjectImageRefs(ctx)
	require.NoError(t, err)
	images := image.NewImageService(f.db, f.docker, nil, nil, nil, nil, nil, nil).WithRebuildAdviceReaders(scannedOld, nil)
	containers := NewContainerService(nil, f.docker, images, settingsService, projects)

	details, err := containers.GetContainerDetails(ctx, "c-old")
	require.NoError(t, err)
	require.NotNil(t, details.UpdateInfo.RebuildAdvice)
	require.Equal(t, &imagetypes.RebuildCompose{Source: "build", Project: "demo", Service: "app", ProjectPath: stack}, details.UpdateInfo.RebuildAdvice.Compose)
}

// Feature gate and deadline through the real evidence query behind the container list.
func TestContainerListAdviceFollowsTheRealEvidenceQuery(t *testing.T) {
	f := newAdviceInventory(t)
	ctx := t.Context()
	settingsService, err := settings.NewSettingsService(ctx, f.db)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, settingsService.Stop(context.WithoutCancel(ctx))) })
	completed := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	require.NoError(t, f.db.Create(&vulnerability.VulnerabilityScanRecord{ID: "sha256:old", Status: "completed", ScanTime: completed, CompletedAt: &completed}).Error)
	require.NoError(t, f.db.Create(&vulnerability.VulnerabilityScanItem{ImageID: "sha256:old", VulnerabilityID: "CVE-2026-0001", PkgName: "openssl", InstalledVersion: "1", FixedVersion: "2", Severity: "HIGH", SeverityRank: 3}).Error)
	evidence := query.NewService(f.db, &config.Config{}, nil, settingsService, nil, nil, func(context.Context) vulnerabilitytypes.ThreatIntelStatus {
		return vulnerabilitytypes.ThreatIntelStatus{}
	}, nil)
	_, containers := f.services(evidence.RebuildEvidence)
	advised := func() map[string]bool {
		listed, listErr := containers.ListContainersPaginated(ctx, pagination.QueryParams{Limit: -1, Filters: map[string]string{}}, true, true, true, "")
		require.NoError(t, listErr)
		out := map[string]bool{}
		for _, item := range listed.Items {
			out[item.ID] = item.UpdateInfo.RebuildAdvice != nil
		}
		return out
	}
	require.NoError(t, settingsService.SetBoolSetting(ctx, features.VulnerabilityManagementSettingKey, false))
	require.Equal(t, map[string]bool{"c-old": false, "c-new": false}, advised(), "vulnerability management off: no advice")
	require.NoError(t, settingsService.SetBoolSetting(ctx, features.VulnerabilityManagementSettingKey, true))
	require.Equal(t, map[string]bool{"c-old": true, "c-new": false}, advised())

	_, blocked := f.services(func(blockCtx context.Context, _ []string) (map[string]query.RebuildEvidence, error) {
		select {
		case <-blockCtx.Done():
			return nil, blockCtx.Err()
		case <-time.After(6 * time.Second): // only reached without the decorator's deadline
			return nil, errors.New("unbounded evidence read")
		}
	})
	started := time.Now()
	listed, err := blocked.ListContainersPaginated(ctx, pagination.QueryParams{Limit: -1, Filters: map[string]string{}}, true, true, true, "")
	require.NoError(t, err)
	require.Less(t, time.Since(started), 5*time.Second, "a stalled evidence read is bounded")
	for _, item := range listed.Items {
		require.Nil(t, item.UpdateInfo.RebuildAdvice)
	}
}
