// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original rebuild advice regressions through the real project list and detail readers.

package project

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	"github.com/florianfinn/docklet-next/backend/pkg/pagination"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/updater/labels"
)

// adviceProjectsFixture has a managed stack "demo" (local build service app, db with a
// tag update) and a runtime-only stack "rt" (web with a tag update, local app), each
// local service on a scanned image with qualifying findings.
func adviceProjectsFixture(t *testing.T, evidenceErr error) *ProjectService {
	t.Helper()
	svc, root := runtimeIdentityFixture(t)
	row := runtimeIdentityProject(t, svc, root, "demo-id", "demo", "services:\n  app:\n    build: ./app\n    image: demo-app:latest\n  db:\n    image: example.com/db:1.0\n    labels:\n      "+labels.LabelUpdateStrategy+": tag\n")
	require.NoError(t, os.MkdirAll(filepath.Join(row.Path, "app"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(row.Path, "app", "Dockerfile"), []byte("FROM scratch\n"), 0o600))
	compose := func(project, service string, extra map[string]string) map[string]string {
		out := map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": service, "com.docker.compose.oneoff": "False", "com.docker.compose.config-hash": "hash-" + project + "-" + service}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	tag := map[string]string{labels.LabelUpdateStrategy: "tag"}
	// Real Compose containers record where they were created; the managed stack owns them.
	owned := func(extra map[string]string) map[string]string {
		out := map[string]string{"com.docker.compose.project.working_dir": row.Path, "com.docker.compose.project.config_files": filepath.Join(row.Path, "compose.yaml")}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	containers := []container.Summary{
		{ID: "c-demo-app", Names: []string{"/demo-app-1"}, Image: "demo-app:latest", ImageID: "img-demo", State: container.StateRunning, Labels: compose("demo", "app", owned(nil))},
		{ID: "c-demo-db", Names: []string{"/demo-db-1"}, Image: "example.com/db:1.0", ImageID: "img-db", State: container.StateRunning, Labels: compose("demo", "db", owned(tag))},
		{ID: "c-rt-web", Names: []string{"/rt-web-1"}, Image: "example.com/web:1.0", ImageID: "img-web", State: container.StateRunning, Labels: compose("rt", "web", tag)},
		{ID: "c-rt-app", Names: []string{"/rt-app-1"}, Image: "rt-app:latest", ImageID: "img-rt", State: container.StateRunning, Labels: compose("rt", "app", nil)},
	}
	checked := time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
	latest := "1.1"
	for _, c := range containers {
		record := imageupdate.ImageUpdateRecord{ID: "container::" + c.ID, ContainerID: c.ID, ImageID: c.ImageID, PolicyKey: imageref.UpdatePolicyKey(c.Image, c.Labels), UpdateType: imageupdate.UpdateTypeLocal, CheckTime: checked}
		repo, version, _ := strings.Cut(c.Image, ":")
		record.Repository, record.Tag = repo, version
		if c.Labels[labels.LabelUpdateStrategy] == "tag" {
			record.Platform = new("native-v1:classic:linux/amd64")
			record.CurrentDigest, record.LatestDigest = new("sha256:"+strings.Repeat("a", 64)), new("sha256:"+strings.Repeat("b", 64))
			record.UpdateType, record.HasUpdate, record.LatestVersion = "tag", true, &latest
		}
		require.NoError(t, svc.db.Create(&record).Error)
	}
	// The Docker API applies label filters, as the Compose SDK's project-scoped list relies on.
	server := httptest.NewServer(labelFilteredContainersInternal(containers, newProjectRuntimeDockerServer(t, containers).Config.Handler))
	t.Cleanup(server.Close)
	// Project details list the stack through the Compose SDK, which dials DOCKER_HOST.
	t.Setenv("DOCKER_HOST", dockerHostFromProjectRuntimeServerURL(t, server.URL))
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, server)}
	read := func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		if evidenceErr != nil {
			return nil, evidenceErr
		}
		scanned := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
		return map[string]query.RebuildEvidence{"img-demo": {Count: 2, HighestSeverity: "CRITICAL", CompletedAt: scanned}, "img-rt": {Count: 1, HighestSeverity: "HIGH", CompletedAt: scanned}}, nil
	}
	svc.imageService = image.NewImageService(svc.db, svc.dockerService, nil, nil, nil, nil, nil, nil).WithRebuildAdviceReaders(read, func(context.Context, string) *time.Time { return nil })
	svc.initChildren(nil, nil)
	return svc
}

func labelFilteredContainersInternal(containers []container.Summary, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/containers/json") {
			next.ServeHTTP(w, r)
			return
		}
		var filters map[string]map[string]bool
		_ = json.Unmarshal([]byte(r.URL.Query().Get("filters")), &filters)
		out := []container.Summary{}
		for _, c := range containers {
			keep := true
			for expr := range filters["label"] {
				key, value, hasValue := strings.Cut(expr, "=")
				got, ok := c.Labels[key]
				keep = keep && ok && (!hasValue || got == value)
			}
			if keep {
				out = append(out, c)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
}

func localState(rows []projecttypes.Details, id, service string) string {
	for _, row := range rows {
		if row.ID == id && row.UpdateInfo != nil {
			if info := row.UpdateInfo.ServiceUpdates[service].UpdateInfo; info != nil {
				return info.State
			}
		}
	}
	return ""
}

func serviceAdvice(rows []projecttypes.Details, id, service string) (found, advised bool) {
	for _, row := range rows {
		if row.ID != id {
			continue
		}
		if row.UpdateInfo == nil {
			return true, false
		}
		info := row.UpdateInfo.ServiceUpdates[service].UpdateInfo
		return true, info != nil && info.RebuildAdvice != nil
	}
	return false, false
}

func TestProjectReadersCarryRebuildAdvice(t *testing.T) {
	svc := adviceProjectsFixture(t, nil)
	ctx := t.Context()
	for name, params := range map[string]pagination.QueryParams{
		"plain list":       {Limit: -1},
		"status sort":      {Limit: -1, Sort: "status"},
		"updates filtered": {Limit: -1, Filters: map[string]string{"updates": "has_update"}},
	} {
		rows, _, err := svc.ListProjects(ctx, params)
		require.NoError(t, err, name)
		found, advised := serviceAdvice(rows, "demo-id", "app")
		require.True(t, found, name)
		require.True(t, advised, "%s: the managed local build service carries advice", name)
		_, dbAdvised := serviceAdvice(rows, "demo-id", "db")
		require.False(t, dbAdvised, "%s: a service with a real update never carries advice", name)
		if name == "updates filtered" {
			found, advised = serviceAdvice(rows, "compose:rt", "app")
			require.True(t, found, "the runtime-only stack joins the updates view")
			require.True(t, advised, "the discovered local service carries advice")
		}
	}
	details, err := svc.GetProjectDetails(ctx, "demo-id", projecttypes.DetailsOptions{IncludeUpdateInfo: true})
	require.NoError(t, err)
	_, advised := serviceAdvice([]projecttypes.Details{details}, "demo-id", "app")
	require.True(t, advised, "project details carry advice")
	require.False(t, details.UpdateInfo.HasUpdate && details.UpdateInfo.ServiceUpdates["app"].UpdateInfo.HasUpdate, "advice is never an update")
}

func TestProjectReadersSurviveEvidenceFailure(t *testing.T) {
	svc := adviceProjectsFixture(t, errors.New("evidence store unavailable"))
	ctx := t.Context()
	for name, params := range map[string]pagination.QueryParams{
		"plain list":       {Limit: -1},
		"status sort":      {Limit: -1, Sort: "status"},
		"updates filtered": {Limit: -1, Filters: map[string]string{"updates": "has_update"}},
	} {
		rows, _, err := svc.ListProjects(ctx, params)
		require.NoError(t, err, name)
		found, advised := serviceAdvice(rows, "demo-id", "app")
		require.True(t, found, name)
		require.False(t, advised, name)
		require.Equal(t, "local", localState(rows, "demo-id", "app"), "%s: the managed service keeps its base state", name)
		if name == "updates filtered" {
			found, advised = serviceAdvice(rows, "compose:rt", "app")
			require.True(t, found, "the runtime-only stack still joins the updates view")
			require.False(t, advised, "the discovered local service carries no advice after a failed evidence read")
			require.Equal(t, "local", localState(rows, "compose:rt", "app"))
		}
	}
	details, err := svc.GetProjectDetails(ctx, "demo-id", projecttypes.DetailsOptions{IncludeUpdateInfo: true})
	require.NoError(t, err)
	require.NotNil(t, details.UpdateInfo)
	_, advised := serviceAdvice([]projecttypes.Details{details}, "demo-id", "app")
	require.False(t, advised)
}
