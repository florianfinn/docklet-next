// Source: docklet-next/issues/886
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original route boundary proofs for the credential removal.

package tailnet

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane"
)

type countingSettings struct{ saves int }

func (c *countingSettings) GetStringSetting(_ context.Context, _, fallback string) string {
	return fallback
}
func (c *countingSettings) UpdateSettingValues(context.Context, []libarcane.SettingUpdate) error {
	c.saves++
	return nil
}

// T6: the removal needs a global administrator even beside a settings-write grant, and exists on the hub only.
func TestRemoveCredentialRouteBoundary(t *testing.T) {
	for _, tc := range []struct {
		name               string
		admin, agent, rule bool
		code, saves        int
	}{
		{"administrator", true, false, true, http.StatusOK, 1},
		{"non-admin with settings write", false, false, false, http.StatusForbidden, 0},
		{"non-admin before the operation", false, false, true, http.StatusForbidden, 0},
		{"agent mode", true, true, true, http.StatusNotFound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &countingSettings{}
			var service *Service
			if !tc.agent {
				service = newService(NewManager(ManagerConfig{StateDir: t.TempDir()}), NewStore(backend), "example-hub", "")
			}
			router := echo.New()
			api := humaecho.NewWithGroup(router, router.Group("/api"), huma.DefaultConfig("remove-test", "1"))
			api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
				ps := authz.NewPermissionSet()
				ps.UserID = "example-reader"
				ps.AddGlobal(authz.PermSettingsWrite)
				if tc.admin {
					ps = authz.SudoPermissionSet()
				}
				next(huma.WithValue(ctx, middleware.ContextKeyUserPermissions, ps))
			})
			if tc.rule {
				api.UseMiddleware(middleware.AccessMiddleware(api))
			}
			NewModule(service).RegisterRoutes(api)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/settings/connections/tailnet", nil))
			require.Equal(t, tc.code, rec.Code, rec.Body.String())
			require.Equal(t, tc.saves, backend.saves)
			if tc.code == http.StatusOK {
				require.Contains(t, rec.Body.String(), `"secretConfigured":false`)
			}
		})
	}
}
