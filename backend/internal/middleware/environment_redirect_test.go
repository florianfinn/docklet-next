// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proof that a Direct agent cannot send hub requests to another address.

package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/types/user"
)

func TestDirectAgentCannotRedirectForwardedRequests(t *testing.T) {
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer other.Close()
	agent := httptest.NewServer(http.RedirectHandler(other.URL+"/taken", http.StatusTemporaryRedirect))
	defer agent.Close()

	allow := func(context.Context, *echo.Context) (*authz.PermissionSet, *user.Actor, bool) {
		return authz.SudoPermissionSet(), nil, true
	}
	resolve := func(context.Context, string) (string, *string, bool, error) {
		return agent.URL, new("example"), true, nil
	}
	router := echo.New()
	router.Use(NewEnvProxyMiddlewareWithParamAndRegistry("0", "id", resolve, allow, nil, edge.NewTunnelRegistry(), func(*http.Request) bool { return true }))
	missing := func(c *echo.Context) error { return c.NoContent(http.StatusTeapot) }
	router.Any("/api/environments/:id/*", missing)
	hub := httptest.NewServer(router)
	defer hub.Close()

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		var body io.Reader = http.NoBody // A client follows a redirect only when it can repeat the body.
		if method == http.MethodPost {
			body = strings.NewReader(`{}`)
		}
		request, err := http.NewRequestWithContext(t.Context(), method, hub.URL+"/api/environments/example-host/images", body)
		require.NoError(t, err)
		answer, err := client.Do(request)
		require.NoError(t, err)
		_ = answer.Body.Close()
		require.NotEqual(t, http.StatusTeapot, answer.StatusCode, "the request was not forwarded")
		require.Empty(t, answer.Header.Get("Location"), "the browser must not follow the agent either")
	}
	for _, path := range []string{"/containers/example/logs", "/containers/example/terminal"} {
		conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(hub.URL, "http")+"/api/environments/example-host/ws"+path, nil)
		if err == nil {
			_, _, _ = conn.Read(t.Context())
			_ = conn.CloseNow()
		}
	}
	require.Zero(t, reached.Load())
}
