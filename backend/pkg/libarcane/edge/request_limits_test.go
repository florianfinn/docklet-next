// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proofs for the limits on tunnel peers before and after authentication.

package edge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/florianfinn/docklet-next/types/notification"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

const limitsCredential = "example"

type countingBody struct {
	io.Reader
	read atomic.Int64
}

func (b *countingBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.read.Add(int64(n))
	return n, err
}
func (b *countingBody) Close() error { return nil }

func limitsServer(registry *TunnelRegistry) (*TunnelServer, *echo.Echo) {
	server := NewTunnelServerWithRegistry(registry, func(_ context.Context, token string) (string, error) {
		if token != limitsCredential {
			return "", errors.New("invalid token")
		}
		return "env-limits", nil
	}, nil)
	router := echo.New()
	router.POST("/poll", server.HandlePoll)
	router.GET("/connect", server.HandleConnect)
	return server, router
}

func TestPollRefusesAnUnauthenticatedBodyWithoutReadingIt(t *testing.T) {
	_, router := limitsServer(NewTunnelRegistry())
	for name, token := range map[string]string{"no token": "", "wrong token": "other", "valid token": limitsCredential} {
		t.Run(name, func(t *testing.T) {
			body := &countingBody{Reader: strings.NewReader(`{"transport":"` + strings.Repeat("a", 8<<20) + `"}`)}
			request := httptest.NewRequest(http.MethodPost, "/poll", body)
			if token != "" {
				request.Header.Set(HeaderAgentToken, token)
			}
			answer := httptest.NewRecorder()
			router.ServeHTTP(answer, request)
			if token == limitsCredential {
				require.Equal(t, http.StatusBadRequest, answer.Code)
				require.LessOrEqual(t, body.read.Load(), int64(maxTunnelPollBodySize+1))
				return
			}
			require.Equal(t, http.StatusUnauthorized, answer.Code)
			require.Zero(t, body.read.Load())
		})
	}
}

func dialLimits(t *testing.T, router http.Handler) *websocket.Conn {
	t.Helper()
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http")+"/connect", nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

func TestFirstTunnelMessageIsSmallAndPrompt(t *testing.T) {
	server, router := limitsServer(NewTunnelRegistry())
	server.registrationWait = 200 * time.Millisecond

	t.Run("oversized", func(t *testing.T) {
		conn := dialLimits(t, router)
		_ = wsjson.Write(t.Context(), conn, &TunnelMessage{Type: MessageTypeRegister, AgentToken: limitsCredential, AgentInstance: strings.Repeat("a", maxTunnelRegistrationSize)})
		_, _, err := conn.Read(t.Context())
		require.Equal(t, websocket.StatusMessageTooBig, websocket.CloseStatus(err))
	})
	t.Run("silent", func(t *testing.T) {
		conn := dialLimits(t, router)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, _, err := conn.Read(ctx)
		require.Error(t, err)
		require.NoError(t, ctx.Err(), "the hub kept a silent connection open")
	})
}

// The real register message fits, and the normal limit applies after it.
func TestRegisteredTunnelKeepsTheLargeMessageLimit(t *testing.T) {
	registry := NewTunnelRegistry()
	server, router := limitsServer(registry)
	received := make(chan int, 1)
	server.SetEventCallback(func(_ context.Context, _ notification.DispatchOrigin, event *TunnelEvent) error {
		received <- len(event.MetadataJSON)
		return nil
	})
	conn := dialLimits(t, router)
	client := &TunnelClient{cfg: &Config{AgentToken: limitsCredential}, agentInstanceID: "agent-limits"}
	require.NoError(t, wsjson.Write(t.Context(), conn, client.registerMessageInternal()))
	var answer TunnelMessage
	require.NoError(t, wsjson.Read(t.Context(), conn, &answer))
	require.True(t, answer.Accepted)
	metadata := []byte(`"` + strings.Repeat("a", 200<<10) + `"`)
	require.NoError(t, wsjson.Write(t.Context(), conn, &TunnelMessage{Type: MessageTypeEvent, Event: &TunnelEvent{Type: "container.start", MetadataJSON: metadata}}))
	select {
	case size := <-received:
		require.Equal(t, len(metadata), size)
	case <-time.After(5 * time.Second):
		t.Fatal("a normal message after registration did not arrive")
	}
}

func TestEventBurstNeverSuppressesANotification(t *testing.T) {
	tunnel := NewAgentTunnelWithConn("env-limits", nil)
	stored := 0
	for range 10 * storedEventBurst {
		if tunnel.refuseEvent(&TunnelEvent{Type: "container.start"}) == "" {
			stored++
		}
	}
	require.InDelta(t, storedEventBurst, stored, 5)
	require.Empty(t, tunnel.refuseEvent(&TunnelEvent{Type: TunnelEventTypeNotificationDispatch, MetadataJSON: make([]byte, 512<<10)}))
	require.Equal(t, eventRefusalSize, tunnel.refuseEvent(&TunnelEvent{Type: TunnelEventTypeNotificationDispatch, MetadataJSON: make([]byte, maxDispatchBytes+1)}))
	other := NewAgentTunnelWithConn("env-other", nil)
	require.Equal(t, eventRefusalSize, other.refuseEvent(&TunnelEvent{Type: "container.start", MetadataJSON: make([]byte, maxStoredEventBytes+1)}))
	require.Empty(t, other.refuseEvent(&TunnelEvent{Type: "container.start"}))
}
