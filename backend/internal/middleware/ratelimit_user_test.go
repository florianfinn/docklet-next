// Source: docklet-next/docs/design/identity.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proof that the password change limit belongs to a user, not to an address.

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

func TestPerUserRateLimitSeparatesUsersBehindOneAddress(t *testing.T) {
	router := echo.New()
	api := humaecho.New(router, huma.DefaultConfig("test", "1"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithValue(ctx, ContextKeyUserID, ctx.Header("X-Example-User")))
	})
	huma.Register(api, huma.Operation{OperationID: "limited", Method: http.MethodPost, Path: "/limited", Middlewares: PerUserRateLimit(api, 5, 5)}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	post := func(user string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/limited", http.NoBody)
		request.Header.Set("X-Example-User", user)
		answer := httptest.NewRecorder()
		router.ServeHTTP(answer, request)
		return answer
	}
	for range 5 {
		require.Equal(t, http.StatusNoContent, post("first").Code)
	}
	limited := post("first")
	require.Equal(t, http.StatusTooManyRequests, limited.Code)
	require.Equal(t, "60", limited.Header().Get("Retry-After"))
	require.Equal(t, http.StatusNoContent, post("second").Code)
}
