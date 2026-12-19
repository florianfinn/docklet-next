// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 typed unreadable .env refusal through Direct and Edge.

package project

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
	dto "github.com/florianfinn/docklet-next/types/project"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

// BE2.1/BE2.2: editor save, workspace apply and legacy down answer the typed 400
// over Direct and Edge; no body, activity error or message names the host path.
func TestProjectEnvUnreadableProblemDirectEdge(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	for _, transport := range []string{"Direct", "Edge"} {
		t.Run(transport, func(t *testing.T) {
			f := newLifecycleFixture(t)
			workspace, err := f.service.GetProjectWorkspace(t.Context(), f.project.ID)
			require.NoError(t, err)
			envPath := filepath.Join(f.project.Path, ".env")
			require.NoError(t, os.Chmod(envPath, 0))
			t.Cleanup(func() { _ = os.Chmod(envPath, 0o600) })

			agent := echo.New()
			agent.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
				return func(c *echo.Context) error {
					ctx := context.WithValue(c.Request().Context(), middleware.ContextKeyUserPermissions, authz.SudoPermissionSet())
					ctx = context.WithValue(ctx, user.CurrentUserContextKey{}, &user.SystemUser)
					c.SetRequest(c.Request().WithContext(ctx))
					return next(c)
				}
			})
			config := huma.DefaultConfig("project", "test")
			config.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", func(typ reflect.Type, hint string) string {
				for typ.Kind() == reflect.Pointer {
					typ = typ.Elem()
				}
				return strings.NewReplacer("/", "_", ".", "_", "-", "_").Replace(typ.PkgPath()) + "_" + huma.DefaultSchemaNamer(typ, hint)
			})
			api := humaecho.NewWithGroup(agent, agent.Group("/api"), config)
			RegisterProjects(api, f.service, f.activity, handlerutil.NewActivityAppContext(t.Context()))
			for _, path := range []string{"/environments/{id}/projects/{projectId}", "/environments/{id}/projects/{projectId}/workspace", "/environments/{id}/projects/{projectId}/down"} {
				item := api.OpenAPI().Paths[path]
				op := item.Put
				if op == nil {
					op = item.Post
				}
				require.Len(t, op.Responses["400"].Content["application/problem+json"].Schema.OneOf, 2, path)
			}
			server := httptest.NewServer(agent)
			t.Cleanup(server.Close)
			registry := edge.NewTunnelRegistry()
			endpoint := server.URL
			token := rand.Text()
			if transport == "Edge" {
				registry.Register("remote", systemProtectionTunnel(t, agent, token))
				endpoint = "edge://example"
			}
			hub := echo.New()
			hub.Use(middleware.NewEnvProxyMiddlewareWithParamAndRegistry("0", "id", func(context.Context, string) (string, *string, bool, error) { return endpoint, &token, true, nil }, func(context.Context, *echo.Context) (*authz.PermissionSet, *user.Actor, bool) {
				return authz.SudoPermissionSet(), &user.SystemUser, true
			}, nil, registry, nil, middleware.EnvironmentProxySecurity{HTTPClient: server.Client()}))
			hub.PUT("/api/environments/:id/*", func(c *echo.Context) error { return c.NoContent(500) })
			hub.POST("/api/environments/:id/*", func(c *echo.Context) error { return c.NoContent(500) })

			base := "/api/environments/remote/projects/" + f.project.ID
			workspaceBody := func() (*bytes.Buffer, string) {
				manifest := dto.WorkspaceUpdateManifest{FileTreeRevision: workspace.FileTreeRevision, FileChanges: []dto.WorkspaceFileChange{{Operation: dto.FileOpCreateFile, RelativePath: "notes.txt", UploadIndex: new(0)}}}
				encoded, err := json.Marshal(manifest)
				require.NoError(t, err)
				var body bytes.Buffer
				writer := multipart.NewWriter(&body)
				require.NoError(t, writer.WriteField("manifest", string(encoded)))
				part, err := writer.CreateFormFile("files", "upload.txt")
				require.NoError(t, err)
				_, err = part.Write([]byte("synthetic notes\n"))
				require.NoError(t, err)
				require.NoError(t, writer.Close())
				return &body, writer.FormDataContentType()
			}
			for _, tc := range []struct {
				name string
				req  func() *http.Request
			}{
				{"save", func() *http.Request {
					body, _ := json.Marshal(map[string]string{"composeContent": lifecycleOriginal, "envContent": "STACK_INPUT=changed\n"})
					r := httptest.NewRequest(http.MethodPut, base, bytes.NewReader(body))
					r.Header.Set("Content-Type", "application/json")
					return r
				}},
				{"workspace", func() *http.Request {
					body, contentType := workspaceBody()
					r := httptest.NewRequest(http.MethodPut, base+"/workspace", body)
					r.Header.Set("Content-Type", contentType)
					return r
				}},
			} {
				response := httptest.NewRecorder()
				hub.ServeHTTP(response, tc.req())
				require.Equal(t, 400, response.Code, tc.name+": "+response.Body.String())
				var problem dto.EnvUnreadableProblem
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &problem), tc.name)
				require.Equal(t, "project.env-unreadable", problem.Code, tc.name)
				require.Equal(t, ".env", problem.File, tc.name)
				require.Equal(t, os.Geteuid(), problem.UID, tc.name)
				require.Equal(t, os.Getegid(), problem.GID, tc.name)
				require.NotContains(t, response.Body.String(), f.root, tc.name)
			}
			require.NoFileExists(t, filepath.Join(f.project.Path, "notes.txt"))

			// The legacy down handler maps the same refusal (the route itself runs as a runtime run).
			ctx := context.WithValue(t.Context(), user.CurrentUserContextKey{}, &user.SystemUser)
			_, downErr := (&ProjectHandler{projectService: f.service, activityService: f.activity, appCtx: t.Context()}).DownProject(ctx, &DownProjectInput{EnvironmentID: "0", ProjectID: f.project.ID})
			var downProblem *dto.EnvUnreadableProblem
			require.ErrorAs(t, downErr, &downProblem)
			require.Equal(t, 400, downProblem.GetStatus())
			require.Equal(t, os.Geteuid(), downProblem.UID)

			var runs []activity.Activity
			require.NoError(t, f.db.Find(&runs).Error)
			var messages []activity.ActivityMessage
			require.NoError(t, f.db.Find(&messages).Error)
			stored, err := json.Marshal([]any{runs, messages})
			require.NoError(t, err)
			require.Contains(t, string(stored), ".env is not readable", "the activity records the coded failure")
			require.False(t, strings.Contains(string(stored), f.root), "activity rows never carry the host path")
		})
	}
}
