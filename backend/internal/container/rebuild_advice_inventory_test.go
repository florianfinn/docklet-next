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
	"sync/atomic"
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
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	"github.com/florianfinn/docklet-next/types/features"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	vulnerabilitytypes "github.com/florianfinn/docklet-next/types/vulnerability"
	dockercontainer "github.com/moby/moby/api/types/container"
	dockerimage "github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

const (
	adviceRef   = "demo-app:latest"
	adviceOldID = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	adviceNewID = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type adviceInventory struct {
	db     *database.DB
	docker *docker.DockerClientService
	checks *imageupdate.ImageUpdateService
	moved  atomic.Bool
}

// newAdviceInventory starts with no observations and exposes the daemon's
// different reference spellings in list and inspect after a tag moves.
func newAdviceInventory(t *testing.T, ref string) *adviceInventory {
	t.Helper()
	db, err := database.InitializeHub(t.Context(), sqlitestore.URL(filepath.Join(t.TempDir(), "advice.db")), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	f := &adviceInventory{db: db}
	old := dockercontainer.Summary{ID: "c-old", Names: []string{"/old"}, Image: ref, ImageID: adviceOldID, State: "running", Labels: map[string]string{"com.docker.compose.project": "demo", "com.docker.compose.service": "app"}}
	latest := dockercontainer.Summary{ID: "c-new", Names: []string{"/new"}, Image: ref, ImageID: adviceNewID, State: "running", Labels: map[string]string{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		moved := f.moved.Load()
		switch {
		case strings.HasSuffix(path, "/info"):
			_, _ = w.Write([]byte(`{"DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]}`))
		case strings.HasSuffix(path, "/containers/json"):
			listed := old
			rows := []dockercontainer.Summary{listed}
			if moved {
				listed.Image = listed.ImageID
				rows = []dockercontainer.Summary{listed, latest}
			}
			_ = json.NewEncoder(w).Encode(rows)
		case strings.HasSuffix(path, "/images/json"):
			rows := []dockerimage.Summary{{ID: adviceOldID, RepoTags: []string{ref}, Created: 1763000000}}
			if moved {
				rows[0].RepoTags = nil
				rows = append(rows, dockerimage.Summary{ID: adviceNewID, RepoTags: []string{ref}, Created: 1764000000})
			}
			_ = json.NewEncoder(w).Encode(rows)
		case strings.Contains(path, "/images/") && strings.HasSuffix(path, "/json"):
			queried := strings.TrimSuffix(strings.SplitN(path, "/images/", 2)[1], "/json")
			id := adviceOldID
			switch {
			case queried == ref && moved || queried == adviceNewID && moved:
				id = adviceNewID
			case queried == ref || queried == adviceOldID && !moved:
			default:
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id": id, "RepoTags": []string{ref}, "RepoDigests": []string{strings.TrimSuffix(ref, ":latest") + "@" + id},
				"Identity": map[string]any{"Build": []map[string]string{{"Ref": "example-build"}}},
				"Created":  "2026-11-13T00:00:00Z",
			})
		case strings.Contains(path, "/containers/") && strings.HasSuffix(path, "/json"):
			id := strings.TrimSuffix(path[strings.LastIndex(path, "/containers/")+len("/containers/"):], "/json")
			for _, c := range []dockercontainer.Summary{old, latest} {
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
	cli, err := client.New(client.WithHost(server.URL), client.WithAPIVersion("1.53"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	f.docker = docker.NewDockerClientService(t.Context(), nil, nil, nil).WithClient(cli)
	f.checks = imageupdate.NewImageUpdateService(db, nil, nil, f.docker, nil, nil, nil)
	return f
}

func (f *adviceInventory) observe(t *testing.T, ref string) {
	t.Helper()
	checked, err := f.checks.ReadLocalUpdateInfo(t.Context(), ref)
	require.NoError(t, err)
	require.Equal(t, "local", checked.State)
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
	return map[string]query.RebuildEvidence{adviceOldID: {Count: 2, HighestSeverity: "CRITICAL", CompletedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}}, nil
}

func TestRebuildAdviceFollowsTheRunningImageAfterATagMove(t *testing.T) {
	ctx := t.Context()
	f := newAdviceInventory(t, adviceRef)
	f.observe(t, adviceRef)
	images, containers := f.services(scannedOld)

	before, err := containers.GetContainerDetails(ctx, "c-old")
	require.NoError(t, err)
	require.NotNil(t, before.UpdateInfo)
	require.NotNil(t, before.UpdateInfo.RebuildAdvice)
	checked := before.UpdateInfo.CheckedAt
	require.False(t, checked.IsZero())
	oldScan := before.UpdateInfo.RebuildAdvice.ScannedAt
	require.NotNil(t, before.UpdateInfo.RebuildAdvice.ImageCreated)

	f.moved.Store(true)
	for _, phase := range []string{"before recheck", "after recheck"} {
		t.Run(phase, func(t *testing.T) {
			rechecked := phase == "after recheck"
			if rechecked {
				f.observe(t, adviceRef)
			}
			rows, _, err := images.ListImagesPaginated(ctx, pagination.QueryParams{Limit: -1})
			require.NoError(t, err)
			require.Len(t, rows, 2)
			for _, row := range rows {
				if row.ID == adviceNewID {
					if rechecked {
						require.NotNil(t, row.UpdateInfo)
						require.Equal(t, "local", row.UpdateInfo.State)
						require.Nil(t, row.UpdateInfo.RebuildAdvice, "the current image has no completed scan")
					} else {
						require.Nil(t, row.UpdateInfo, "the new image has not been observed")
					}
				}
			}

			listed, err := containers.ListContainersPaginated(ctx, pagination.QueryParams{Limit: -1}, true, true, true, "")
			require.NoError(t, err)
			require.Len(t, listed.Items, 2)
			for _, item := range listed.Items {
				if item.ID != "c-old" {
					require.False(t, item.UpdateInfo != nil && item.UpdateInfo.RebuildAdvice != nil)
					continue
				}
				require.Equal(t, adviceOldID, item.Image, "Docker lists the old image ID as the reference")
				require.NotNil(t, item.UpdateInfo, "list preserves the old local check")
				require.Equal(t, item.Image, item.UpdateInfo.ImageRef, "the projected reference matches the list consumer")
				require.Equal(t, "local", item.UpdateInfo.State)
				require.True(t, checked.Equal(item.UpdateInfo.CheckedAt))
				require.NotNil(t, item.UpdateInfo.RebuildAdvice)
				require.Equal(t, adviceOldID, item.UpdateInfo.RebuildAdvice.ImageID)
				require.True(t, oldScan.Equal(item.UpdateInfo.RebuildAdvice.ScannedAt))
				require.Nil(t, item.UpdateInfo.RebuildAdvice.Compose)
			}
			details, err := containers.GetContainerDetails(ctx, "c-old")
			require.NoError(t, err)
			require.Equal(t, adviceRef, details.Image, "inspect still reports Config.Image")
			require.NotNil(t, details.UpdateInfo, "detail preserves the old local check")
			require.Equal(t, "local", details.UpdateInfo.State)
			require.True(t, checked.Equal(details.UpdateInfo.CheckedAt))
			require.NotNil(t, details.UpdateInfo.RebuildAdvice)
			require.True(t, oldScan.Equal(details.UpdateInfo.RebuildAdvice.ScannedAt))
			require.Nil(t, details.UpdateInfo.RebuildAdvice.ImageCreated, "inspect of the untagged old ID is unavailable")
		})
	}
}

func TestRebuildAdviceFailureLeavesInventoryIntact(t *testing.T) {
	f := newAdviceInventory(t, adviceRef)
	f.observe(t, adviceRef)
	f.moved.Store(true)
	f.observe(t, adviceRef)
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
	require.ElementsMatch(t, []string{adviceOldID, adviceNewID}, ids)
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
	ref := projects.BuildLocalImageTag("demo-id", "demo", "app")
	f := newAdviceInventory(t, ref)
	f.observe(t, ref)
	ctx := t.Context()
	settingsService, err := settings.NewSettingsService(ctx, f.db)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, settingsService.Stop(context.WithoutCancel(ctx))) })
	root := filepath.Join(t.TempDir(), "projects")
	stack := filepath.Join(root, "demo")
	require.NoError(t, os.MkdirAll(stack, 0o755))
	require.NoError(t, settingsService.SetStringSetting(ctx, "projectsDirectory", root))
	require.NoError(t, os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte("services:\n  app:\n    build: .\n"), 0o600))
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
	f := newAdviceInventory(t, adviceRef)
	f.observe(t, adviceRef)
	f.moved.Store(true)
	f.observe(t, adviceRef)
	ctx := t.Context()
	settingsService, err := settings.NewSettingsService(ctx, f.db)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, settingsService.Stop(context.WithoutCancel(ctx))) })
	completed := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	require.NoError(t, f.db.Create(&vulnerability.VulnerabilityScanRecord{ID: adviceOldID, Status: "completed", ScanTime: completed, CompletedAt: &completed}).Error)
	require.NoError(t, f.db.Create(&vulnerability.VulnerabilityScanItem{ImageID: adviceOldID, VulnerabilityID: "CVE-2026-0001", PkgName: "openssl", InstalledVersion: "1", FixedVersion: "2", Severity: "HIGH", SeverityRank: 3}).Error)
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
