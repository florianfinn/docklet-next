// Source: docklet-next/docs/design/runtime-history.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original proof that host capacity needs an administrator, also for keys and agent tokens.

package history

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
)

func TestCapacityNeedsAnAdministrator(t *testing.T) {
	router := echo.New()
	api := humaecho.New(router, huma.DefaultConfig("test", "1"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithValue(ctx, middleware.ContextKeyUserPermissions, authz.EnvironmentPermissionSet("example-host")))
	})
	New(nil, nil).RegisterRoutes(api, false)
	answer := httptest.NewRecorder()
	router.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/history/capacity", nil))
	require.Equal(t, http.StatusForbidden, answer.Code)
}
