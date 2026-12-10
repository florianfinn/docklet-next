// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original managed build and untracked Compose observation regressions; #747 one hub-local container list per pass.

package updater

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/apikey"
	"github.com/florianfinn/docklet-next/backend/internal/auth"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	containers "github.com/florianfinn/docklet-next/backend/internal/container"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	projectpkg "github.com/florianfinn/docklet-next/backend/internal/project"
	"github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/florianfinn/docklet-next/backend/internal/role"
	policy "github.com/florianfinn/docklet-next/backend/internal/updater/children/policies"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	"github.com/florianfinn/docklet-next/backend/pkg/pagination"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	"github.com/florianfinn/docklet-next/types/base"
	containerDTO "github.com/florianfinn/docklet-next/types/container"
	"github.com/florianfinn/docklet-next/types/contract"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	checkDTO "github.com/florianfinn/docklet-next/types/imageupdate"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	schedulerDTO "github.com/florianfinn/docklet-next/types/scheduler"
	versionDTO "github.com/florianfinn/docklet-next/types/version"
	"github.com/labstack/echo/v5"
	dockercontainer "github.com/moby/moby/api/types/container"
	dockerimage "github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	engineAPI "go.getarcane.app/updater"
)

const (
	acceptanceProjectID   = "9c47d2ea-afa1-4552-873a-b7e4f352ba84"
	acceptanceDeployRef   = imageref.LocalBuildRegistry + "/managed-compose-9c47d2ea/app:latest"
	acceptanceExternalRef = "external-compose-app:latest"
)

func TestComposeLocalObservationsHubDirectAndEdge(t *testing.T) {
	for _, mode := range []string{"hub", "direct", "edge", "direct-v28", "edge-v28"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			node := newPolicyFixture(t)
			remote := mode != "hub"
			legacy := strings.HasSuffix(mode, "-v28")
			services := newObservationServices(t, node)
			hub := node
			env := "0"
			var envs *environment.EnvironmentService
			var localRequests atomic.Int32

			if remote {
				hub = newPolicyFixture(t)
				node.s.config.AgentMode = true
				router := echo.New()
				router.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
					return func(c *echo.Context) error {
						if c.Request().URL.Path == checkDTO.LocalCheckAgentPath {
							localRequests.Add(1)
						}
						return next(c)
					}
				})
				apiConfig := huma.DefaultConfig("observation agent", "test")
				apiConfig.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", func(t reflect.Type, hint string) string {
					sum := sha256.Sum256([]byte(t.String()))
					return fmt.Sprintf("%s%x", huma.DefaultSchemaNamer(t, hint), sum[:4])
				})
				api := humaecho.NewWithGroup(router, router.Group("/api"), apiConfig)
				api.UseMiddleware(auth.NewHumaMiddleware(api, &auth.AuthService{}, nil, nil, nil, node.s.config))
				services.register(api, node, handlerutil.NewActivityAppContext(ctx))
				router.HEAD("/api/environments/0/system/health", func(c *echo.Context) error { return c.NoContent(200) })
				router.GET("/api/app-version", func(c *echo.Context) error {
					info := versionDTO.Info{AgentContractVersion: contract.AgentHubVersion, AgentContractFingerprint: contract.AgentHubFingerprint}
					if legacy {
						info.AgentContractVersion, info.AgentContractFingerprint = 28, contract.AgentHubV28Fingerprint
					}
					return c.JSON(200, info)
				})
				var server *httptest.Server
				env, server = connectPolicyTestAgent(t, hub, router, node.s.config, strings.HasPrefix(mode, "edge"))
				roles := role.NewRoleService(hub.db)
				keys := apikey.NewApiKeyService(hub.db, user.NewUserService(hub.db, roles, nil), roles)
				envs = environment.NewEnvironmentService(hub.db, server.Client(), nil, nil, hub.s.deps.Settings, keys)
				hub.s.deps.ImageUpdates = imageupdate.NewImageUpdateService(nil, nil, nil, nil, nil, nil, nil)
				hub.s.deps.ImageUpdates.ConfigureHubReads(envs.ProxyJSONRequest, nil)
			}
			targets := hub.s.policyTargets(envs, services.containers)
			hub.p.ports.targets = targets
			hub.p.ports.check = func(ctx context.Context, env, target string) (*projectDTO.UpdateInfo, error) {
				if !remote {
					return node.s.CheckProjectUpdates(ctx, target)
				}
				var out base.ApiResponse[*projectDTO.UpdateInfo]
				err := envs.ProxyJSONRequest(ctx, env, http.MethodPost, "/api/environments/0/updater/projects/"+target+"/check", nil, &out)
				return out.Data, err
			}

			var rowCount int64
			require.NoError(t, node.db.Model(&imageupdate.ImageUpdateRecord{}).Count(&rowCount).Error)
			require.Zero(t, rowCount)
			checked, err := hub.p.ports.check(ctx, env, acceptanceProjectID)
			require.NoError(t, err)
			requireProjectLocal(t, checked)
			for _, id := range []string{"project::" + acceptanceProjectID + "::app", services.buildID, "container::managed-app"} {
				var row imageupdate.ImageUpdateRecord
				require.NoError(t, node.db.First(&row, "id = ?", id).Error)
				require.Equal(t, "local", row.UpdateInfo().State, id)
				require.True(t, imageupdate.SameUpdateReference(row.UpdateInfo().ImageRef, acceptanceDeployRef), id)
			}
			services.requireManagedReads(t, envs, env)

			// Compare the complete host outcome using the same targets, with the
			// side observation suppressed on the first run.
			var planWithout, planWith []string
			hub.p.ports.targets = func(ctx context.Context, env string) ([]updateTarget, error) {
				planned, err := targets(ctx, env)
				for i := range planned {
					planned[i].ObserveLocal = false
				}
				return planned, err
			}
			run := func(plan *[]string) schedulerDTO.Outcome {
				outcome, err := hub.s.runUpdateCheckHost(ctx, hub.p, env, func(ids []string) error {
					*plan = ids
					return nil
				})
				require.NoError(t, err)
				return outcome
			}
			without := run(&planWithout)
			require.Equal(t, schedulerDTO.Succeeded, without.Status)
			require.Len(t, without.Targets, 1)
			hub.p.ports.targets = targets
			with := run(&planWith)
			require.Equal(t, without, with)
			require.Equal(t, planWithout, planWith)
			require.NoError(t, hub.db.Model(&policy.Policy{}).Count(&rowCount).Error)
			require.EqualValues(t, 1, rowCount)
			require.NoError(t, node.db.Model(&imageupdate.ImageUpdateRecord{}).Where("image_id = ? OR container_id = ?", services.pulledID, "pulled-app").Count(&rowCount).Error)
			require.Zero(t, rowCount, "untracked pulled image must not be written")
			require.NoError(t, node.db.Model(&imageupdate.ImageUpdateRecord{}).Where("tag = ? AND repository = ?", "latest", "docker.io/library/missing-app").Count(&rowCount).Error)
			require.Zero(t, rowCount, "failed inspect must not write an observation")
			require.Zero(t, services.registryRequests.Load(), "local-only producers must never ask a registry")
			if legacy {
				require.Zero(t, localRequests.Load(), "local-only request must never reach an older agent")
				require.Zero(t, services.externalInspects.Load())
				return
			}
			require.EqualValues(t, 1, services.externalInspects.Load(), "replicas share one observation of the ref")
			if remote {
				require.EqualValues(t, 3, localRequests.Load(), "one request per distinct untracked ref, including the absent image")
			}
			detail := services.containerDetail(t, envs, env, "external-app")
			require.NotNil(t, detail.UpdateInfo)
			require.Equal(t, "local", detail.UpdateInfo.State)
			require.NotNil(t, detail.UpdateInfo.RebuildAdvice)
			require.Equal(t, &imageDTO.RebuildCompose{Source: "external", Project: "external-compose", Service: "app"}, detail.UpdateInfo.RebuildAdvice.Compose)
		})
	}
}

// #747: two untracked local references in one hub-local pass list the
// daemon's containers once; each reference still records its consumers.
func TestUntrackedComposeObservationListsContainersOncePerPass(t *testing.T) {
	node := newPolicyFixture(t)
	services := newObservationServices(t, node)
	targets := []updateTarget{
		{Kind: "container", ID: "external-app", ImageRef: acceptanceExternalRef, ObserveLocal: true},
		{Kind: "container", ID: "managed-app", ImageRef: acceptanceDeployRef, ObserveLocal: true},
	}
	before := services.containerLists.Load()
	node.s.observeUntrackedComposeImages(t.Context(), "0", targets, nil)
	require.EqualValues(t, 1, services.containerLists.Load()-before, "one container list for the whole pass")
	for _, id := range []string{"container::external-app", "container::managed-app"} {
		var row imageupdate.ImageUpdateRecord
		require.NoError(t, node.db.First(&row, "id = ?", id).Error, id)
		require.Equal(t, "local", row.UpdateInfo().State, id)
	}
}

type observationServices struct {
	docker                             *docker.DockerClientService
	projects                           *projectpkg.ProjectService
	containers                         *containers.ContainerService
	images                             *image.ImageService
	checks                             *imageupdate.ImageUpdateService
	buildID, pulledID                  string
	registryRequests, externalInspects atomic.Int32
	containerLists                     atomic.Int32
	// onDockerRequest runs before each fake daemon answer when set.
	onDockerRequest func()
}

type rejectingRegistryTransport struct {
	requests *atomic.Int32
}

func (r rejectingRegistryTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.requests.Add(1)
	return nil, errors.New("unexpected registry request")
}

func newObservationServices(t *testing.T, f *policyFixture) *observationServices {
	t.Helper()
	ctx := t.Context()
	s := &observationServices{buildID: "sha256:" + strings.Repeat("a", 64), pulledID: "sha256:" + strings.Repeat("c", 64)}
	externalID := "sha256:" + strings.Repeat("b", 64)
	const registryRepo = "registry.example.com/app"
	pulledRef := registryRepo + ":latest"
	root := t.TempDir()
	dir := filepath.Join(root, "managed")
	require.NoError(t, os.Mkdir(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("name: managed-compose\nservices:\n  app:\n    build: .\n    platform: linux/amd64\n    pull_policy: never\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o600))
	require.NoError(t, f.s.deps.Settings.SetStringSetting(ctx, "projectsDirectory", root))
	absentDir := filepath.Join(root, "archived-source")
	makeContainer := func(id, project, ref, imageID, workdir string) dockercontainer.Summary {
		return dockercontainer.Summary{ID: id, Names: []string{"/" + id}, Image: ref, ImageID: imageID, State: "running",
			Labels: map[string]string{
				"com.docker.compose.project": project, "com.docker.compose.service": "app",
				"com.docker.compose.project.working_dir": workdir, "com.docker.compose.project.config_files": filepath.Join(workdir, "compose.yaml"),
				"com.docker.compose.container-number": "1", "com.docker.compose.oneoff": "False",
			}}
	}
	rows := []dockercontainer.Summary{
		makeContainer("managed-app", "managed-compose", acceptanceDeployRef, s.buildID, dir),
		makeContainer("external-app", "external-compose", acceptanceExternalRef, externalID, absentDir),
		makeContainer("external-replica", "external-compose", "docker.io/library/"+acceptanceExternalRef, externalID, absentDir),
		makeContainer("pulled-app", "external-pulled", pulledRef, s.pulledID, absentDir),
		makeContainer("missing-app", "external-missing", "missing-app:latest", "sha256:"+strings.Repeat("d", 64), absentDir),
		makeContainer("opted-out-app", "external-opted-out", "opted-out-app:latest", "sha256:"+strings.Repeat("e", 64), absentDir),
	}
	// The update-check opt-out also excludes the side observation (AF-2).
	rows[len(rows)-1].Labels[imageref.UpdateCheckLabel] = "false"
	listedImages := []dockerimage.Summary{
		{ID: s.buildID, RepoTags: []string{acceptanceDeployRef}},
		{ID: externalID, RepoTags: []string{acceptanceExternalRef}},
		{ID: s.pulledID, RepoTags: []string{pulledRef}},
	}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.onDockerRequest != nil {
			s.onDockerRequest()
		}
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/info"):
			_, _ = w.Write([]byte(`{"OSType":"linux","Architecture":"amd64","DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]}`))
		case strings.HasSuffix(path, "/containers/json"):
			s.containerLists.Add(1)
			_ = json.NewEncoder(w).Encode(rows)
		case strings.HasSuffix(path, "/images/json"):
			_ = json.NewEncoder(w).Encode(listedImages)
		case strings.Contains(path, "/images/") && strings.HasSuffix(path, "/json"):
			ref := strings.TrimSuffix(strings.SplitN(path, "/images/", 2)[1], "/json")
			for _, item := range listedImages {
				tag := item.RepoTags[0]
				if !imageupdate.SameUpdateReference(ref, tag) && ref != item.ID {
					continue
				}
				identity := `"Build":[{"Ref":"example-build"}]`
				if tag == pulledRef {
					identity = fmt.Sprintf(`"Pull":[{"Repository":%q}]`, registryRepo)
				}
				if imageupdate.SameUpdateReference(ref, acceptanceExternalRef) {
					s.externalInspects.Add(1)
				}
				_, _ = fmt.Fprintf(w, `{"Id":%q,"RepoTags":[%q],"RepoDigests":[%q],"Identity":{%s},"Os":"linux","Architecture":"amd64","Created":"2026-11-20T08:00:00Z"}`, item.ID, tag, strings.TrimSuffix(tag, ":latest")+"@"+item.ID, identity)
				return
			}
			http.NotFound(w, r)
		case strings.Contains(path, "/containers/") && strings.HasSuffix(path, "/json"):
			id := strings.TrimSuffix(strings.SplitN(path, "/containers/", 2)[1], "/json")
			for _, item := range rows {
				if item.ID == id {
					_ = json.NewEncoder(w).Encode(dockercontainer.InspectResponse{ID: item.ID, Name: item.Names[0], Image: item.ImageID, Config: &dockercontainer.Config{Image: item.Image, Labels: item.Labels}, State: &dockercontainer.State{Status: item.State}})
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(daemon.Close)
	cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.53"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	s.docker = docker.NewDockerClientService(ctx, nil, nil, nil).WithClient(cli)
	settings := f.s.deps.Settings
	registries := registry.NewContainerRegistryService(f.db, nil, nil, nil, &http.Client{Transport: rejectingRegistryTransport{&s.registryRequests}})
	s.checks = imageupdate.NewImageUpdateService(f.db, settings, registries, s.docker, nil, nil, nil)
	s.images = image.NewImageService(f.db, s.docker, registries, s.checks, nil, nil, settings, nil)
	s.images.WithRebuildAdviceReaders(func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		return map[string]query.RebuildEvidence{externalID: {Count: 1, HighestSeverity: "HIGH", CompletedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}}, nil
	}, nil)
	s.projects = projectpkg.NewProjectService(f.db, settings, nil, s.images, s.docker, nil, registries, &config.Config{ProjectsDirectory: root}, nil, nil)
	require.NoError(t, f.db.Create(&projectpkg.Project{ID: acceptanceProjectID, Name: "Display name", Path: dir, DirName: new("managed"), ComposeProjectName: new("managed-compose"), Status: projectpkg.ProjectStatusRunning}).Error)
	s.containers = containers.NewContainerService(nil, s.docker, s.images, settings, s.projects)
	f.s.deps.Projects, f.s.deps.Docker, f.s.deps.ImageUpdates = s.projects, s.docker, s.checks
	f.s.engine, err = engineAPI.New(engineAPI.Config{DockerClientProvider: fakeDockerClientProviderInternal{client: cli}, RegistryDigestResolver: registries})
	require.NoError(t, err)
	return s
}

func (s *observationServices) register(api huma.API, f *policyFixture, app handlerutil.ActivityAppContext) {
	settings := f.s.deps.Settings
	imageupdate.RegisterImageUpdates(api, s.checks, nil, app)
	containers.New(s.containers, s.docker, settings, nil).RegisterRoutes(api, app)
	image.RegisterImages(api, s.docker, s.images, s.checks, settings, nil, nil, app)
	projectpkg.RegisterProjects(api, s.projects, nil, app)
	RegisterUpdater(api, f.s, app)
}

func (s *observationServices) containerDetail(t *testing.T, envs *environment.EnvironmentService, env, id string) containerDTO.Details {
	t.Helper()
	ctx := t.Context()
	if envs == nil {
		detail, err := s.containers.GetContainerDetails(ctx, id)
		require.NoError(t, err)
		return detail
	}
	var detail base.ApiResponse[containerDTO.Details]
	require.NoError(t, envs.ProxyJSONRequest(ctx, env, http.MethodGet, "/api/environments/0/containers/"+id, nil, &detail))
	require.True(t, detail.Success)
	return detail.Data
}

func (s *observationServices) requireManagedReads(t *testing.T, envs *environment.EnvironmentService, env string) {
	t.Helper()
	ctx := t.Context()
	var images []imageDTO.Summary
	var containers []containerDTO.Summary
	var detail projectDTO.Details
	var projects []projectDTO.Details
	if envs == nil {
		var err error
		images, _, err = s.images.ListImagesPaginated(ctx, pagination.QueryParams{Limit: -1})
		require.NoError(t, err)
		listed, err := s.containers.ListContainersPaginated(ctx, pagination.QueryParams{Limit: -1}, true, false, true, "")
		require.NoError(t, err)
		containers = listed.Items
		detail, err = s.projects.GetProjectDetails(ctx, acceptanceProjectID, projectDTO.DetailsOptions{IncludeUpdateInfo: true})
		require.NoError(t, err)
		projects, _, err = s.projects.ListProjects(ctx, pagination.QueryParams{Limit: -1})
		require.NoError(t, err)
	} else {
		var imagePage base.Paginated[imageDTO.Summary]
		var containerPage base.Paginated[containerDTO.Summary]
		var projectResponse base.ApiResponse[projectDTO.Details]
		var projectPage base.Paginated[projectDTO.Details]
		get := func(path string, out any) {
			require.NoError(t, envs.ProxyJSONRequest(ctx, env, http.MethodGet, "/api/environments/0/"+path, nil, out))
		}
		get("images?limit=20", &imagePage)
		get("containers?limit=20", &containerPage)
		get("projects/"+acceptanceProjectID+"/updates", &projectResponse)
		get("projects?limit=20", &projectPage)
		images, containers, detail, projects = imagePage.Data, containerPage.Data, projectResponse.Data, projectPage.Data
	}
	imageStates := map[string]string{}
	for _, row := range images {
		if row.UpdateInfo != nil {
			imageStates[row.ID] = row.UpdateInfo.State
		}
	}
	require.Equal(t, "local", imageStates[s.buildID], "image list")
	containerStates := map[string]string{}
	for _, row := range containers {
		if row.UpdateInfo != nil {
			containerStates[row.ID] = row.UpdateInfo.State
		}
	}
	require.Equal(t, "local", containerStates["managed-app"], "container list")
	running := s.containerDetail(t, envs, env, "managed-app")
	require.NotNil(t, running.UpdateInfo)
	require.Equal(t, "local", running.UpdateInfo.State, "container detail")
	requireProjectLocal(t, detail.UpdateInfo)
	require.Len(t, projects, 1)
	requireProjectLocal(t, projects[0].UpdateInfo)
}

func requireProjectLocal(t *testing.T, info *projectDTO.UpdateInfo) {
	t.Helper()
	require.NotNil(t, info)
	app, ok := info.ServiceUpdates["app"]
	require.True(t, ok, "build-only service must be part of the project projection")
	require.Equal(t, acceptanceDeployRef, app.ImageRef)
	require.NotNil(t, app.UpdateInfo)
	require.Equal(t, "local", app.UpdateInfo.State)
	require.False(t, info.HasUpdate)
}
