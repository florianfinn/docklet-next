// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proofs for the limits on tunnel peers before and after authentication.

package edge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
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
	server, _ := limitsServer(NewTunnelRegistry())
	passed := make(chan string, 2*storedEventBurst)
	server.SetEventCallback(func(_ context.Context, _ notification.DispatchOrigin, event *TunnelEvent) error {
		passed <- event.Type
		return nil
	})
	logs := new(bytes.Buffer)
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	send := func(event *TunnelEvent) {
		// Every message arrives on a new session of the same host.
		server.handleEvent(t.Context(), NewAgentTunnelWithConn("env-limits", nil), &TunnelMessage{Type: MessageTypeEvent, Event: event})
	}
	send(&TunnelEvent{Type: TunnelEventTypeNotificationDispatch, Title: "backup-failed", MetadataJSON: make([]byte, maxDispatchBytes+1)})
	for range 2 * storedEventBurst {
		send(&TunnelEvent{Type: "container.start"})
	}
	send(&TunnelEvent{Type: strings.Repeat("a", maxStoredEventBytes+1)})
	send(&TunnelEvent{Type: TunnelEventTypeNotificationDispatch, Title: "backup-failed", MetadataJSON: make([]byte, 512<<10)})

	counts := map[string]int{}
	for counts[TunnelEventTypeNotificationDispatch] == 0 || len(passed) > 0 {
		select {
		case kind := <-passed:
			counts[kind]++
		case <-time.After(5 * time.Second):
			t.Fatal("the notification did not pass")
		}
	}
	require.Equal(t, 1, counts[TunnelEventTypeNotificationDispatch])
	require.InDelta(t, storedEventBurst, counts["container.start"], 5)
	require.Less(t, logs.Len(), 16<<10, "refusals must not fill the log either")
	require.Contains(t, logs.String(), "title=backup-failed")
}

func TestRefusedEventNamesTheNotificationKind(t *testing.T) {
	rate := newEventRate()
	require.Equal(t, eventRefusalSize, rate.refuse(&TunnelEvent{Type: "container.start", MetadataJSON: make([]byte, maxStoredEventBytes+1)}))
	require.Empty(t, rate.refuse(&TunnelEvent{Type: "container.start"}))
	require.Equal(t, "backup-failed", refusedEventLabel("backup-failed"))
	require.Len(t, refusedEventLabel(strings.Repeat("a", 1000)), 64)
}

func TestForwardedBodyForAnEdgeHostIsLimited(t *testing.T) {
	require.Equal(t, 512<<20, maxProxiedRequestBody)
	router := echo.New()
	router.POST("/forward", func(c *echo.Context) error {
		return ProxyHTTPRequest(c, NewAgentTunnelWithConn("env-limits", nil), "/api/example")
	})
	body := &countingBody{Reader: io.LimitReader(zeroReader{}, maxProxiedRequestBody+(8<<20))}
	answer := httptest.NewRecorder()
	router.ServeHTTP(answer, httptest.NewRequest(http.MethodPost, "/forward", body))
	require.Equal(t, http.StatusRequestEntityTooLarge, answer.Code)
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { return len(p), nil }
