// Source: docklet-next/issues/880
// Revision: f3f48a1f9afb71beebd8b9efbd164dc03f4600d9
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 producer and hub proxy proof for the stack-root hint.

package project

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
	dto "github.com/florianfinn/docklet-next/types/project"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/labstack/echo/v5"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

func TestStackRootProjectHintThroughHubProxy(t *testing.T) {
	const definition = "services:\n  app:\n    image: registry.example.com/app:1\n"
	const selection = "COMPOSE_FILE=repo/compose.yaml\n"
	service, root := runtimeIdentityFixture(t)
	row := runtimeIdentityProject(t, service, root, "project", "example-root", definition)
	base := filepath.Join(row.Path, "repo")
	require.NoError(t, os.Mkdir(base, 0755))
	compose := filepath.Join(base, "compose.yaml")
	require.NoError(t, os.Rename(filepath.Join(row.Path, "compose.yaml"), compose))
	env := filepath.Join(row.Path, ".env")
	require.NoError(t, os.WriteFile(env, []byte(selection), 0600))

	existing := composeContainer("example-app", "repo", "app", base, container.StateRunning)
	existing.Labels[api.ConfigFilesLabel] = compose
	daemon := absenceDockerServer(t, []container.Summary{existing}, nil, false, false)
	t.Setenv("DOCKER_HOST", dockerHostFromProjectRuntimeServerURL(t, daemon.URL))
	service.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, daemon)}
	service.initChildren(nil, nil)

	agentRouter := echo.New()
	agentRouter.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			ctx := context.WithValue(c.Request().Context(), middleware.ContextKeyUserPermissions, authz.SudoPermissionSet())
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	})
	config := huma.DefaultConfig("project", "test")
	config.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", func(typ reflect.Type, hint string) string {
		for typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		return typ.PkgPath() + "." + huma.DefaultSchemaNamer(typ, hint)
	})
	agentAPI := humaecho.NewWithGroup(agentRouter, agentRouter.Group("/api"), config)
	RegisterProjects(agentAPI, service, nil, handlerutil.NewActivityAppContext(t.Context()))
	agent := httptest.NewServer(agentRouter)
	defer agent.Close()

	hub := echo.New()
	hub.Use(middleware.NewEnvProxyMiddlewareWithParamAndRegistry("0", "id",
		func(context.Context, string) (string, *string, bool, error) {
			return agent.URL, new("example-token"), true, nil
		},
		func(context.Context, *echo.Context) (*authz.PermissionSet, *user.Actor, bool) {
			return authz.SudoPermissionSet(), &user.Actor{ID: "example-operator"}, true
		},
		nil, nil, nil))
	hub.GET("/api/environments/:id/*", func(c *echo.Context) error { return c.NoContent(http.StatusTeapot) })

	get := func(handler http.Handler, path string) map[string]any {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var body map[string]any
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		return body
	}
	const local = "/api/environments/0/projects"
	const proxied = "/api/environments/example-agent/projects"
	detail := get(hub, proxied+"/project")
	data := detail["data"].(map[string]any)
	require.Equal(t, map[string]any{"observed": "repo", "stored": "example-root"}, data["composeProjectHint"])
	require.Equal(t, get(agentRouter, local+"/project"), detail)
	require.EqualValues(t, 1, data["serviceCount"])
	require.EqualValues(t, 0, data["runningCount"])
	list := get(hub, proxied)
	listed := list["data"].([]any)[0].(map[string]any)
	require.NotContains(t, listed, "composeProjectHint")
	require.EqualValues(t, 0, listed["runningCount"])

	// The hint is gone as soon as the inputs declare a name, even if the
	// same containers are still present. The old wire shape omits the field.
	require.NoError(t, os.WriteFile(compose, []byte("name: ${STACK_NAME:-example-root}\n"+definition), 0600))
	require.NotContains(t, get(hub, proxied+"/project")["data"], "composeProjectHint")
	require.NoError(t, os.WriteFile(compose, []byte(definition), 0600))
	require.NoError(t, os.WriteFile(env, []byte(selection+"COMPOSE_PROJECT_NAME=example-root\n"), 0600))
	require.NotContains(t, get(hub, proxied+"/project")["data"], "composeProjectHint")

	external := filepath.Join(row.Path, "recorded.env")
	require.NoError(t, os.WriteFile(external, []byte(selection+"COMPOSE_PROJECT_NAME=example-root\n"), 0600))
	require.NoError(t, os.WriteFile(env, []byte(selection), 0600))
	recorded := existing
	recorded.Labels = map[string]string{}
	for key, value := range existing.Labels {
		recorded.Labels[key] = value
	}
	recorded.Labels[projects.EnvironmentFileLabel] = external
	ctx := projects.WithComposeContainerLabels(t.Context(), func(context.Context) ([]map[string]string, error) {
		return []map[string]string{recorded.Labels}, nil
	})
	detailRecorded, err := service.GetProjectDetails(ctx, row.ID, dto.DetailsOptions{})
	require.NoError(t, err)
	require.Nil(t, detailRecorded.ComposeProjectHint)

	writeStackRootHintWebFixture(t, detail, list)
}

func writeStackRootHintWebFixture(t *testing.T, detail, list map[string]any) {
	t.Helper()
	for _, project := range []map[string]any{detail["data"].(map[string]any), list["data"].([]any)[0].(map[string]any)} {
		project["createdAt"], project["updatedAt"] = "", ""
		project["path"] = "/srv/projects/example-root"
	}
	payload, err := json.MarshalIndent(map[string]any{"detail": detail, "list": list}, "", "  ")
	require.NoError(t, err)
	const header = `// Source: docklet-next/issues/880
// Revision: f3f48a1f9afb71beebd8b9efbd164dc03f4600d9
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 fixture from TestStackRootProjectHintThroughHubProxy.

`
	body := header + "export default " + string(payload) + ";\n"
	path := "../../../web/src/data/http/testdata/stack-root-project-hint.ts"
	if os.Getenv("UPDATE_WEB_FIXTURES") == "1" {
		require.NoError(t, os.WriteFile(path, []byte(body), 0644))
	}
	expected, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(expected), body, "regenerate fixture with UPDATE_WEB_FIXTURES=1")
}
