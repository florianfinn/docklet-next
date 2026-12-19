// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 env-write label route over the real hub proxy, Direct and Edge, with simple-user decisions.

package project

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

// B6.11, B6.13: the hub forwards the route Direct and over the Edge allowlist; the agent
// edits its own file and 409/422 codes pass unchanged. Simple users are decided by the hub.
func TestEnvWriteLabelThroughTheProxy(t *testing.T) {
	for _, transport := range []string{"direct", "edge"} {
		t.Run(transport, func(t *testing.T) {
			agentFixture, revision := envLabelFixture(t, envLabelMap)
			hub, _ := envLabelFixture(t, envLabelMap)
			agent := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				suffix := strings.TrimPrefix(r.URL.Path, "/api/environments/0/projects/")
				id, ok := strings.CutSuffix(suffix, "/env-write")
				var request dto.EnvWriteRequest
				if r.Method != http.MethodPut || !ok || json.NewDecoder(r.Body).Decode(&request) != nil {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if err := agentFixture.service.SetEnvWriteLabel(r.Context(), id, request, envLabelOperator); err != nil {
					problem := imageDTO.Neutral(err, "update.persistence-failed", 500)
					w.WriteHeader(problem.Status)
					_ = json.NewEncoder(w).Encode(problem)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})
			server := httptest.NewServer(agent)
			t.Cleanup(server.Close)
			registry := edge.NewTunnelRegistry()
			target := server.URL
			if transport == "edge" {
				lost := false
				conn := &pointOrderConn{handler: agent, lost: &lost}
				tunnel := edge.NewAgentTunnelWithConn("example", conn)
				conn.tunnel = tunnel
				registry.Register("example", tunnel)
				target = "edge://example"
			}
			permissions := authz.SudoPermissionSet()
			router := echo.New()
			group := router.Group("/api")
			group.Use(middleware.NewEnvProxyMiddlewareWithParamAndRegistry("0", "id", func(context.Context, string) (string, *string, bool, error) { return target, nil, true, nil }, func(context.Context, *echo.Context) (*authz.PermissionSet, *user.Actor, bool) {
				return permissions, nil, true
			}, nil, registry, nil, middleware.EnvironmentProxySecurity{}))
			group.Any("/environments/:id/*", func(c *echo.Context) error { return c.NoContent(418) })
			put := func(project, revision string, enabled bool) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				body := fmt.Sprintf(`{"services":["app"],"enabled":%t,"expectedRevision":%q}`, enabled, revision)
				request := httptest.NewRequest(http.MethodPut, "/api/environments/example/projects/"+project+"/env-write", strings.NewReader(body))
				request.Header.Set("Content-Type", "application/json")
				router.ServeHTTP(rec, request)
				return rec
			}

			rec := put(agentFixture.project.ID, revision, true)
			require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
			require.Contains(t, lifecycleFile(t, agentFixture, "compose.yaml"), envWriteLabel+`: "true"`)
			require.Equal(t, envLabelMap, lifecycleFile(t, hub, "compose.yaml"), "the hub's own stack is untouched")

			rec = put(agentFixture.project.ID, revision, false)
			require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "compose.revision-conflict")

			flow := "services:\n  app:\n    image: app:${TAG}\n    labels: { example: keep }\n"
			require.NoError(t, writeEnvLabelFile(agentFixture, flow))
			rec = put(agentFixture.project.ID, envLabelRevision(t, agentFixture), true)
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "compose.label-edit-unsupported")
			require.Equal(t, flow, lifecycleFile(t, agentFixture, "compose.yaml"))

			require.NoError(t, writeEnvLabelFile(agentFixture, envLabelMap))
			current := envLabelRevision(t, agentFixture)
			for level, want := range map[string]int{"restricted": http.StatusForbidden, "unassigned": http.StatusNotFound, "full": http.StatusNoContent} {
				simple := authz.NewPermissionSet()
				simple.UserID = "viewer"
				if level != "unassigned" {
					simple.Assignments = []user.AppAssignment{{EnvironmentID: "example", ProjectID: agentFixture.project.ID, Level: level}}
				}
				permissions = simple
				rec = put(agentFixture.project.ID, current, true)
				require.Equal(t, want, rec.Code, "%s: %s", level, rec.Body.String())
			}
			require.Contains(t, lifecycleFile(t, agentFixture, "compose.yaml"), envWriteLabel+`: "true"`, "only the full assignment wrote")
		})
	}
}

func writeEnvLabelFile(f *lifecycleFixture, compose string) error {
	return os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(compose), 0640)
}
