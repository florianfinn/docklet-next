// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original rebuild advice and Compose mapping regressions.

package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/stretchr/testify/require"
)

func TestRebuildComposeUsesOnlyDockletProjects(t *testing.T) {
	ctx := t.Context()
	svc, db, projectsDir := setupProjectDestroyTestService(t)
	projectPath := filepath.Join(projectsDir, "demo")
	require.NoError(t, os.MkdirAll(projectPath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projectPath, "compose.yaml"), []byte("services:\n  app:\n    build: .\n    image: demo-app:latest\n  db:\n    image: example.com/db:1\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(projectPath, "Dockerfile"), []byte("FROM scratch\n"), 0o600))
	dirName := "demo"
	require.NoError(t, db.Create(&Project{ID: "demo-id", Name: "demo", DirName: &dirName, Path: projectPath, Status: ProjectStatusRunning}).Error)

	require.Equal(t, &imagetypes.RebuildCompose{Source: "build", Project: "demo", Service: "app", ProjectPath: projectPath}, svc.RebuildCompose(ctx, "demo", "app"))
	require.Equal(t, &imagetypes.RebuildCompose{Source: "image", Project: "demo", Service: "db"}, svc.RebuildCompose(ctx, "demo", "db"))
	require.Nil(t, svc.RebuildCompose(ctx, "demo", "gone"), "a managed project without the service gives no guidance")
	require.Equal(t, &imagetypes.RebuildCompose{Source: "external", Project: "elsewhere", Service: "web"}, svc.RebuildCompose(ctx, "elsewhere", "web"), "labels without a Docklet project name no path")
	for _, names := range [][2]string{{"Demo Project", "app"}, {"demo", "-app"}, {"demo;rm", "app"}, {"demo", "app $(id)"}, {"", "app"}} {
		require.Nil(t, svc.RebuildCompose(ctx, names[0], names[1]), names)
	}
}

func TestProjectRebuildAdviceOnFinalServiceEnvelope(t *testing.T) {
	scanned := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	images := (&image.ImageService{}).WithRebuildAdviceReaders(func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		return map[string]query.RebuildEvidence{"img-web": {Count: 2, HighestSeverity: "HIGH", CompletedAt: scanned}, "img-a": {Count: 1, HighestSeverity: "HIGH", CompletedAt: scanned}, "img-b": {Count: 1, HighestSeverity: "HIGH", CompletedAt: scanned}}, nil
	}, func(context.Context, string) *time.Time { return nil })
	svc := &ProjectService{imageService: images}
	shared := &imagetypes.UpdateInfo{State: "local", ImageRef: "demo-app:latest"}
	original := &projecttypes.UpdateInfo{
		ServiceUpdates:  map[string]projecttypes.ServiceUpdateInfo{"web": {ImageRef: "demo-app:latest", UpdateInfo: shared}, "worker": {ImageRef: "demo-app:latest", UpdateInfo: shared}},
		UpdateInfoByRef: map[string]imagetypes.UpdateInfo{"demo-app:latest": *shared},
	}
	details := []projecttypes.Details{{ID: "demo", UpdateInfo: original, RuntimeServices: []projecttypes.RuntimeService{
		{Name: "web", ContainerID: "c1", ImageID: "img-web"},
		{Name: "worker", ContainerID: "c2", ImageID: "img-a"},
		{Name: "worker", ContainerID: "c3", ImageID: "img-b"},
	}}}
	svc.attachRebuildAdviceInternal(t.Context(), details)

	got := details[0].UpdateInfo
	require.NotNil(t, got.ServiceUpdates["web"].UpdateInfo.RebuildAdvice)
	require.Equal(t, 2, got.ServiceUpdates["web"].UpdateInfo.RebuildAdvice.FindingCount)
	require.Nil(t, got.ServiceUpdates["worker"].UpdateInfo.RebuildAdvice, "replicas on different images give no advice")
	require.Nil(t, got.UpdateInfoByRef["demo-app:latest"].RebuildAdvice, "reference-keyed results never carry advice")
	require.Nil(t, shared.RebuildAdvice, "the shared observation is not written")
	require.Nil(t, original.ServiceUpdates["web"].UpdateInfo.RebuildAdvice, "the original summary map is not written")
}
