// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original runtime image drift recovery-boundary coverage.
package activity

import (
	"context"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImageDriftRecoveryBoundary(t *testing.T) {
	require.True(t, recoveryCodeValid(dto.LifecycleResult{Code: "update.deploy-failed", Recovery: &dto.RecoveryResult{Outcome: "unavailable", Code: "compose.image-drift"}}))
}

func TestImageDriftLocalUpdatePreflightHTTPRefusal(t *testing.T) {
	f := b1Fixture(t)
	c := imageCommand(f.command(), RuntimeUpdateProject)
	h, err := NewRuntimeHTTPService(f.service, RuntimeHTTPPorts{ApplicationContext: t.Context(), Store: func(context.Context, string) (RuntimeStoreBinding, error) { return c.Store, nil }, PrepareTarget: func(context.Context, string, RuntimeTarget) (RuntimeResolvedTarget, error) {
		return RuntimeResolvedTarget{Target: c.Target}, nil
	}, PrepareLifecycle: func(context.Context, string, RuntimeTarget, RuntimeStoreBinding, dto.LifecycleRequest) (*dto.LifecycleIntent, error) {
		return nil, imageDTO.Failure("compose.image-drift", 409)
	}})
	require.NoError(t, err)
	h.SetReady(true)
	router := echo.New()
	api := humaecho.NewWithGroup(router, router.Group("/api"), huma.DefaultConfig("drift", "test"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithContext(ctx, imageGrantContext(c.Actor, "")))
	})
	RegisterImageLifecycle(api, f.service.activity)
	request := httptest.NewRequest(http.MethodPost, "/api/environments/0/updater/projects/"+c.Target.ID+"/update", strings.NewReader(`{"expectedRevision":"`+strings.Repeat("a", 64)+`"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", c.Key)
	request.Header.Set("Prefer", "respond-async")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, 409, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "compose.image-drift")
	snapshot := runtimeBoundarySnapshot(t, f.store)
	require.Empty(t, snapshot.Receipts)
	require.Empty(t, snapshot.Activities)
}
