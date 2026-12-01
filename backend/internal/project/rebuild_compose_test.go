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
	"strings"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/container"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/updater/labels"
)

func TestRebuildComposeUsesOnlyDockletProjects(t *testing.T) {
	ctx := t.Context()
	svc, db, projectsDir := setupProjectDestroyTestService(t)
	projectPath := filepath.Join(projectsDir, "demo")
	require.NoError(t, os.MkdirAll(projectPath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projectPath, "compose.yaml"), []byte("services:\n  app:\n    build: .\n  db:\n    image: example.com/db:1\n  worker:\n    build: .\n    image: example.com/worker:2\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(projectPath, "Dockerfile"), []byte("FROM scratch\n"), 0o600))
	dirName := "demo"
	proj := Project{ID: "demo-id", Name: "demo", DirName: &dirName, Path: projectPath, Status: ProjectStatusRunning}
	require.NoError(t, db.Create(&proj).Error)
	// The real persister records the refs from the project's own model.
	svc.refreshProjectImageRefs(ctx, &proj)

	var stored Project
	require.NoError(t, db.First(&stored, "id = ?", proj.ID).Error)
	require.Equal(t, new(`["demo-app","example.com/worker:2"]`), stored.BuildImageRefsJSON, "the persisted row retains the Compose default")
	deployRef := projects.BuildLocalImageTag(proj.ID, "demo", "app")

	labels := func(project, service string) map[string]string {
		// Label paths are present as on a real container but are never used.
		return map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": service, "com.docker.compose.project.working_dir": "/srv/elsewhere", "com.docker.compose.project.config_files": "/srv/elsewhere/compose.yaml"}
	}
	require.Equal(t, &imagetypes.RebuildCompose{Source: "build", Project: "demo", Service: "app", ProjectPath: projectPath}, svc.RebuildCompose(ctx, labels("demo", "app"), "demo-app"), "Compose's default image name of a build service")
	require.Equal(t, &imagetypes.RebuildCompose{Source: "build", Project: "demo", Service: "app", ProjectPath: projectPath}, svc.RebuildCompose(ctx, labels("demo", "app"), deployRef), "the deterministic deploy tag matches the recorded build service")
	require.Equal(t, &imagetypes.RebuildCompose{Source: "external", Project: "demo", Service: "db"}, svc.RebuildCompose(ctx, labels("demo", "db"), projects.BuildLocalImageTag(proj.ID, "demo", "db")), "a deterministic-looking tag alone is not build evidence")
	require.Equal(t, &imagetypes.RebuildCompose{Source: "build", Project: "demo", Service: "worker", ProjectPath: projectPath}, svc.RebuildCompose(ctx, labels("demo", "worker"), "example.com/worker:2"), "explicit build refs remain supported")
	require.Equal(t, &imagetypes.RebuildCompose{Source: "image", Project: "demo", Service: "db"}, svc.RebuildCompose(ctx, labels("demo", "db"), "example.com/db:1"))
	external := &imagetypes.RebuildCompose{Source: "external", Project: "demo", Service: "app"}
	require.Equal(t, external, svc.RebuildCompose(ctx, labels("demo", "app"), "example.com/other:2"), "an image the project does not record gives no command")
	require.Equal(t, external, svc.RebuildCompose(ctx, labels("demo", "app"), ""))
	require.Equal(t, &imagetypes.RebuildCompose{Source: "external", Project: "elsewhere", Service: "web"}, svc.RebuildCompose(ctx, labels("elsewhere", "web"), "demo-app"), "labels without a Docklet project name no path")
	for _, names := range [][2]string{{"Demo Project", "app"}, {"demo", "-app"}, {"demo;rm", "app"}, {"demo", "app $(id)"}, {"", "app"}} {
		require.Nil(t, svc.RebuildCompose(ctx, labels(names[0], names[1]), "demo-app"), names)
	}
	// The tracked project's directory moved away: named guidance, no command.
	require.NoError(t, os.Rename(projectPath, projectPath+"-moved"))
	require.Equal(t, external, svc.RebuildCompose(ctx, labels("demo", "app"), "demo-app"))
}

func TestProjectRebuildAdviceOnFinalServiceEnvelope(t *testing.T) {
	scanned := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	images := (&image.ImageService{}).WithRebuildAdviceReaders(func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		return map[string]query.RebuildEvidence{"img-web": {Count: 2, HighestSeverity: "HIGH", CompletedAt: scanned}, "img-a": {Count: 1, HighestSeverity: "HIGH", CompletedAt: scanned}, "img-b": {Count: 1, HighestSeverity: "HIGH", CompletedAt: scanned}}, nil
	}, func(context.Context, string) *time.Time { return nil })
	db := setupProjectTestDB(t)
	// The producers' checked-local observations of the running image IDs.
	for _, id := range []string{"img-web", "img-a", "img-b"} {
		require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: id, ImageID: id, Repository: "docker.io/library/demo-app", Tag: "latest", UpdateType: imageupdate.UpdateTypeLocal, CheckTime: scanned}).Error)
	}
	svc := &ProjectService{db: db, imageService: images}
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

func TestDiscoveredRowsMarkReplicasOnDifferentImages(t *testing.T) {
	db := setupProjectTestDB(t)
	target := "3.2.0"
	tagLabels := map[string]string{labels.LabelUpdateStrategy: "tag", "com.docker.compose.project": "mixed", "com.docker.compose.service": "web"}
	require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: new("sha256:" + strings.Repeat("a", 64)), LatestDigest: new("sha256:" + strings.Repeat("b", 64)),
		ID: "container::web", PolicyKey: imageref.UpdatePolicyKey("example:3.1.0", tagLabels), ContainerID: "web", ImageID: "web-img", Repository: "docker.io/library/example", Tag: "3.1.0", HasUpdate: true, UpdateType: "tag", LatestVersion: &target, CheckTime: time.Now()}).Error)
	app := map[string]string{"com.docker.compose.project": "mixed", "com.docker.compose.service": "app"}
	amd := &ocispec.Descriptor{Platform: &ocispec.Platform{OS: "linux", Architecture: "amd64"}}
	arm := &ocispec.Descriptor{Platform: &ocispec.Platform{OS: "linux", Architecture: "arm64"}}
	containers := []container.Summary{
		{ID: "web", Image: "example:3.1.0", ImageID: "web-img", Labels: tagLabels},
		{ID: "app-1", Image: "demo-app:latest", ImageID: "img-a", Labels: app, ImageManifestDescriptor: amd},
		{ID: "app-2", Image: "demo-app:latest", ImageID: "img-b", Labels: app, ImageManifestDescriptor: amd},
		{ID: "cron-1", Image: "demo-cron:latest", ImageID: "img-c", Labels: map[string]string{"com.docker.compose.project": "mixed", "com.docker.compose.service": "cron"}, ImageManifestDescriptor: amd},
		{ID: "cron-2", Image: "demo-cron:latest", ImageID: "img-c", Labels: map[string]string{"com.docker.compose.project": "mixed", "com.docker.compose.service": "cron"}, ImageManifestDescriptor: arm},
		{ID: "one", Image: "demo-one:latest", ImageID: "img-d", Labels: map[string]string{"com.docker.compose.project": "mixed", "com.docker.compose.service": "one"}, ImageManifestDescriptor: amd},
		{ID: "edge-1", Image: "demo-edge:latest", ImageID: "img-e", Labels: map[string]string{"com.docker.compose.project": "mixed", "com.docker.compose.service": "edge"}, ImageManifestDescriptor: arm},
		{ID: "edge-2", Image: "demo-edge:latest", ImageID: "img-e", Labels: map[string]string{"com.docker.compose.project": "mixed", "com.docker.compose.service": "edge"}, ImageManifestDescriptor: &ocispec.Descriptor{Platform: &ocispec.Platform{OS: "linux", Architecture: "arm64", Variant: "v8"}}},
	}
	rows := discoveryListingForTest(image.NewImageService(db, nil, nil, nil, nil, nil, nil, nil)).DiscoveredUpdateRows(t.Context(), containers, nil, "")
	require.Len(t, rows, 1)
	byName := map[string]projecttypes.RuntimeService{}
	for _, service := range rows[0].RuntimeServices {
		byName[service.Name] = service
	}
	require.True(t, byName["app"].ImageIdentityMixed, "replicas on two image IDs collapse into one marked entry")
	require.True(t, byName["cron"].ImageIdentityMixed, "replicas on two platforms collapse into one marked entry")
	require.False(t, byName["one"].ImageIdentityMixed)
	for _, name := range []string{"app", "cron"} {
		id, platform := serviceImageInternal(rows[0].RuntimeServices, name)
		require.Empty(t, id, name)
		require.Empty(t, platform, name)
	}
	id, platform := serviceImageInternal(rows[0].RuntimeServices, "one")
	require.Equal(t, "img-d", id)
	require.Equal(t, "linux/amd64", platform, "the platform witness travels with the project target")
	require.False(t, byName["edge"].ImageIdentityMixed, "linux/arm64 and linux/arm64/v8 are one platform")
	id, platform = serviceImageInternal(rows[0].RuntimeServices, "edge")
	require.Equal(t, "img-e", id)
	require.Equal(t, "linux/arm64", platform)
	// Managed services carry every replica; aliases agree there as well.
	managed := []projecttypes.RuntimeService{{Name: "edge", ContainerID: "a", ImageID: "img-e", ImageManifestDescriptor: arm}, {Name: "edge", ContainerID: "b", ImageID: "img-e", ImageManifestDescriptor: &ocispec.Descriptor{Platform: &ocispec.Platform{OS: "linux", Architecture: "arm64", Variant: "v8"}}}}
	id, _ = serviceImageInternal(managed, "edge")
	require.Equal(t, "img-e", id, "canonical aliases of one platform keep the advice")
}

func TestProjectDetailsMergeRebuildAdviceThroughTheRealEnrichment(t *testing.T) {
	ctx := t.Context()
	db := setupProjectTestDB(t)
	settingsService, err := newSettingsServiceForTest(t, ctx, db)
	require.NoError(t, err)
	runtimeLabels := map[string]string{"com.docker.compose.project": "demo", "com.docker.compose.service": "web"}
	require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: "container::c1", ContainerID: "c1", ImageID: "img-web", PolicyKey: imageref.UpdatePolicyKey("demo-app:latest", runtimeLabels), Repository: "docker.io/library/demo-app", Tag: "latest", UpdateType: imageupdate.UpdateTypeLocal, CheckTime: time.Now()}).Error)
	evidence := func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		return map[string]query.RebuildEvidence{"img-web": {Count: 3, HighestSeverity: "CRITICAL", CompletedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}}, nil
	}
	service := &ProjectService{db: db, settingsService: settingsService, imageService: image.NewImageService(db, nil, nil, nil, nil, nil, nil, nil).WithRebuildAdviceReaders(evidence, func(context.Context, string) *time.Time { return nil })}
	service.initChildren(nil, nil)
	detail := projecttypes.Details{ID: "demo", Services: []types.ServiceConfig{{Name: "web", Image: "demo-app:latest"}}, RuntimeServices: []projecttypes.RuntimeService{{Name: "web", ContainerID: "c1", ImageID: "img-web", Image: "demo-app:latest", ContainerLabels: runtimeLabels}}}
	service.enrichProjectUpdateInfo(ctx, &detail, detail.ComposeProjectName)

	require.NotNil(t, detail.UpdateInfo)
	web := detail.UpdateInfo.ServiceUpdates["web"].UpdateInfo
	require.NotNil(t, web)
	require.Equal(t, "local", web.State)
	require.NotNil(t, web.RebuildAdvice, "the final service envelope of the project details carries the advice")
	require.Equal(t, 3, web.RebuildAdvice.FindingCount)
	require.False(t, detail.UpdateInfo.HasUpdate, "advice never counts as an update")
	for ref, info := range detail.UpdateInfo.UpdateInfoByRef {
		require.Nil(t, info.RebuildAdvice, ref)
	}
}

// The stack directory is translated to the host side without creating anything: a
// configured projects root that is missing stays missing after the guidance read.
func TestRebuildComposeTranslatesWithoutWriting(t *testing.T) {
	ctx := t.Context()
	svc, db, projectsDir := setupProjectDestroyTestService(t)
	projectPath := filepath.Join(projectsDir, "demo")
	require.NoError(t, os.MkdirAll(projectPath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projectPath, "compose.yaml"), []byte("services:\n  app:\n    build: .\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(projectPath, "Dockerfile"), []byte("FROM scratch\n"), 0o600))
	dirName := "demo"
	proj := Project{ID: "demo-id", Name: "demo", DirName: &dirName, Path: projectPath, Status: ProjectStatusRunning}
	require.NoError(t, db.Create(&proj).Error)
	svc.refreshProjectImageRefs(ctx, &proj)
	labels := map[string]string{"com.docker.compose.project": "demo", "com.docker.compose.service": "app"}

	require.NoError(t, svc.settingsService.SetStringSetting(ctx, "projectsDirectory", projectsDir+":/srv/host-projects"))
	require.Equal(t, &imagetypes.RebuildCompose{Source: "build", Project: "demo", Service: "app", ProjectPath: "/srv/host-projects/demo"}, svc.RebuildCompose(ctx, labels, projects.BuildLocalImageTag(proj.ID, "demo", "app")), "the command names the host side of the mapped directory")
	require.NoError(t, svc.settingsService.SetStringSetting(ctx, "projectsDirectory", projectsDir+" : /srv/host-projects "))
	require.Equal(t, &imagetypes.RebuildCompose{Source: "build", Project: "demo", Service: "app", ProjectPath: "/srv/host-projects/demo"}, svc.RebuildCompose(ctx, labels, "demo-app"), "a padded mapping resolves like the shared mapper")

	missing := filepath.Join(t.TempDir(), "absent-root")
	require.NoError(t, svc.settingsService.SetStringSetting(ctx, "projectsDirectory", missing+":/srv/host-projects"))
	require.Equal(t, &imagetypes.RebuildCompose{Source: "external", Project: "demo", Service: "app"}, svc.RebuildCompose(ctx, labels, "demo-app"), "a directory outside the mapping gets no path")
	_, err := os.Stat(missing)
	require.True(t, os.IsNotExist(err), "the guidance read creates no directory")
}

// A configured `local` service (`build:` with an explicit, pulled `image:`) gives no advice
// unless the running image ID itself was observed checked-local (closing review C-1).
func TestProjectAdviceNeedsTheRunningImagesLocalObservation(t *testing.T) {
	scanned := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	images := (&image.ImageService{}).WithRebuildAdviceReaders(func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		return map[string]query.RebuildEvidence{"img-pulled": {Count: 4, HighestSeverity: "CRITICAL", CompletedAt: scanned}, "img-built": {Count: 4, HighestSeverity: "CRITICAL", CompletedAt: scanned}, "img-errored": {Count: 4, HighestSeverity: "CRITICAL", CompletedAt: scanned}}, nil
	}, func(context.Context, string) *time.Time { return nil })
	db := setupProjectTestDB(t)
	// The project row is local by configuration; only the built image has its own observation.
	require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: "project::demo::web", ProjectID: "demo", ServiceName: "web", Repository: "registry.example.com/app", Tag: "1.0", UpdateType: imageupdate.UpdateTypeLocal, CheckTime: scanned}).Error)
	require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: "container::c2", ContainerID: "c2", ImageID: "img-built", Repository: "docker.io/library/demo-worker", Tag: "latest", UpdateType: imageupdate.UpdateTypeLocal, CheckTime: scanned}).Error)
	require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: "img-errored", ImageID: "img-errored", Repository: "registry.example.com/other", Tag: "latest", UpdateType: imageupdate.UpdateTypeLocal, LastError: new("earlier error"), CheckTime: scanned}).Error)
	svc := &ProjectService{db: db, imageService: images}
	local := func() *imagetypes.UpdateInfo { return &imagetypes.UpdateInfo{State: "local"} }
	details := []projecttypes.Details{{ID: "demo", UpdateInfo: &projecttypes.UpdateInfo{ServiceUpdates: map[string]projecttypes.ServiceUpdateInfo{
		"web": {UpdateInfo: local()}, "worker": {UpdateInfo: local()}, "errored": {UpdateInfo: local()},
	}}, RuntimeServices: []projecttypes.RuntimeService{
		{Name: "web", ContainerID: "c1", ImageID: "img-pulled"},
		{Name: "worker", ContainerID: "c2", ImageID: "img-built"},
		{Name: "errored", ContainerID: "c3", ImageID: "img-errored"},
	}}}
	svc.attachRebuildAdviceInternal(t.Context(), details)
	got := details[0].UpdateInfo.ServiceUpdates
	require.Nil(t, got["web"].UpdateInfo.RebuildAdvice, "a pulled image under a build service is not proven local")
	require.Nil(t, got["errored"].UpdateInfo.RebuildAdvice, "an errored observation proves nothing")
	require.NotNil(t, got["worker"].UpdateInfo.RebuildAdvice, "a checked-local container observation of the running image proves it")
}
