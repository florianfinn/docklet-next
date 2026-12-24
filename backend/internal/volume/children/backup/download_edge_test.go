// Source: docklet-next/issues/486
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original proof of the real snapshot producer behind a real Edge tunnel and the hub's tunnel proxy.

package backup

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

func newEdgeStreamRig(t *testing.T, transport string) *streamRig {
	t.Helper()
	r := newStreamRig(t, "h1")
	registry := edge.NewTunnelRegistry()
	server := edge.NewTunnelServerWithRegistry(registry, func(context.Context, string) (string, error) { return "example-edge", nil }, nil)
	hub := echo.New()
	hub.GET("/api/tunnel/connect", server.HandleConnect)
	hub.GET("/api/environments/*", func(c *echo.Context) error {
		tunnel, _ := registry.Get("example-edge").Get()
		return edge.ProxyHTTPRequest(c, tunnel, "/api/environments/0/volumes/backups/row/download")
	})
	manager := httptest.NewServer(hub)
	ctx, cancel := context.WithCancel(t.Context())
	client := edge.NewTunnelClient(&edge.Config{EdgeTransport: transport, ManagerApiUrl: manager.URL, AgentToken: "example", EdgeReconnectInterval: 1}, r.agent(&config.Config{EdgeAgent: true}))
	done := make(chan struct{})
	go func() { defer close(done); client.StartWithErrorChan(ctx, nil) }()
	t.Cleanup(func() {
		cancel()
		registry.Unregister("example-edge")
		<-done
		manager.Close()
	})
	require.Eventually(t, func() bool { _, ok := registry.Get("example-edge").Get(); return ok }, 5*time.Second, 5*time.Millisecond)
	r.client, r.url = manager.Client(), manager.URL+"/api/environments/example-edge/volumes/backups/row/download"
	return r
}

// The Edge download commits while the snapshot still restores and delivers the producer's archive unchanged.
func TestEdgeDownloadStreamsDuringTheRestore(t *testing.T) {
	r := newEdgeStreamRig(t, edge.EdgeTransportWebSocket)
	r.mkdirHold = make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	response := r.get(ctx)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "attachment; filename=row.tar.gz", response.Header.Get("Content-Disposition"))
	require.Empty(t, response.Header.Get("Content-Length"))
	body := readStream(response)
	body.waitBytes(t, body.waitBytes(t, 0))
	close(r.mkdirHold)
	data, err := body.finish(t)
	require.NoError(t, err)
	require.Equal(t, r.archive, gunzip(t, data))
	r.requireReleased()
	require.Equal(t, activitytypes.StatusSuccess, r.activityStatus())
}

// A tar failure after the 200 aborts the browser body, fails the activity and frees the volume.
func TestEdgeDownloadFailureAbortsAndReleases(t *testing.T) {
	r := newEdgeStreamRig(t, edge.EdgeTransportWebSocket)
	r.tarFail = errors.New("synthetic tar failure")
	response := r.get(t.Context())
	require.Equal(t, http.StatusOK, response.StatusCode)
	_, err := readStream(response).finish(t)
	require.Error(t, err)
	r.requireReleased()
	require.Equal(t, activitytypes.StatusFailed, r.activityStatus())
}
