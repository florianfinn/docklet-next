// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original real HTTP access and bounded deploy-consent coverage.
package access_test

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/access"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	project "github.com/florianfinn/docklet-next/types/project"
	user "github.com/florianfinn/docklet-next/types/user"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImageDriftHTTPAccessAndBounds(t *testing.T) {
	for _, level := range []string{"restricted", "full"} {
		for _, count := range []int{0, 1, 33} {
			t.Run(fmt.Sprintf("%s/%d", level, count), func(t *testing.T) {
				mux := echo.New()
				api := humaecho.NewWithGroup(mux, mux.Group("/api"), huma.DefaultConfig("access", "test"))
				permissions := access.Synthesize("operator", []user.AppAssignment{{EnvironmentID: "0", ProjectID: "stack", Level: level}})
				api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
					next(huma.WithContext(ctx, context.WithValue(ctx.Context(), middleware.ContextKeyUserPermissions, permissions)))
				})
				api.UseMiddleware(middleware.AccessMiddleware(api))
				type input struct {
					EnvironmentID string `path:"id"`
					ProjectID     string `path:"projectId"`
					Body          project.DeployOptions
				}
				type output struct {
					Body struct {
						Allowed bool `json:"allowed"`
					}
				}
				called := false
				huma.Register(api, huma.Operation{OperationID: "deploy-project", Method: "POST", Path: "/environments/{id}/projects/{projectId}/up"}, func(context.Context, *input) (*output, error) { called = true; return &output{}, nil })
				accepted := make([]project.ImageDriftAcceptance, count)
				for i := range accepted {
					accepted[i] = project.ImageDriftAcceptance{Service: fmt.Sprintf("service-%d", i), RunningImageRefs: []string{"example.com/app:2"}}
				}
				options := project.DeployOptions{ImageDriftAccepted: accepted}
				if count == 0 {
					options.PullPolicy = "build"
				}
				body, err := json.Marshal(options)
				require.NoError(t, err)
				request := httptest.NewRequest("POST", "/api/environments/0/projects/stack/up", strings.NewReader(string(body)))
				request.Header.Set("Content-Type", "application/json")
				response := httptest.NewRecorder()
				mux.ServeHTTP(response, request)
				if level == "restricted" {
					require.Equal(t, 403, response.Code, response.Body.String())
					require.False(t, called)
				} else if count > 32 {
					require.GreaterOrEqual(t, response.Code, 400)
					require.Less(t, response.Code, 500)
					require.False(t, called)
				} else {
					require.Equal(t, 200, response.Code, response.Body.String())
					require.True(t, called)
				}
			})
		}
	}
}
