// Source: getarcaneapp/arcane/backend/pkg/libarcane/ws/proxy.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Log only sorted forwarded header names; session-bound viewer lifetime and durable validation; dedicated terminal drain lifetime; 1 MiB browser frame limit.

package ws

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/coder/websocket"
	"github.com/florianfinn/docklet-next/backend/pkg/sessionlife"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/httpx"
)

// ProxyHTTP upgrades the incoming client connection and bridges it to remoteWS.
//
// checkOrigin must be the same Origin validator the local WebSocket endpoints
// use. It is required: this upgrade is reached with the caller's session cookie
// already validated, so accepting any Origin would let an attacker-controlled
// page open a terminal or log stream in a remote environment.
// BrowserFrameLimit bounds one browser frame on a hub bridge, matching the hub-local shell route.
const BrowserFrameLimit = 1 << 20

// AgentFrameLimit bounds agent output on both Direct WebSocket bridges.
const AgentFrameLimit = 16 << 20

func ProxyHTTP(w http.ResponseWriter, r *http.Request, remoteWS string, header http.Header, checkOrigin func(*http.Request) bool) error {
	if IsTerminalRequest(r) {
		return proxyTerminalHTTP(w, r, remoteWS, header, checkOrigin)
	}
	if checkOrigin == nil {
		return errors.New("websocket proxy requires an origin validator")
	}

	clientConn, err := Accept(w, r, checkOrigin)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to upgrade client connection", "remoteWs", remoteWS, "err", err)
		return err
	}
	defer func() { _ = clientConn.CloseNow() }()
	viewerCtx, viewerCancel := context.WithCancel(r.Context())
	defer viewerCancel()
	lease, err := sessionlife.Register(viewerCtx, func() { viewerCancel(); _ = clientConn.CloseNow() })
	if err != nil {
		return err
	}
	defer lease.Release()
	// Bound browser input like the hub-local shell.
	clientConn.SetReadLimit(BrowserFrameLimit)

	headerNames := make([]string, 0, len(header))
	for name := range header {
		headerNames = append(headerNames, name)
	}
	sort.Strings(headerNames)
	slog.DebugContext(r.Context(), "attempting websocket dial", "remoteWs", remoteWS, "headerNames", headerNames)
	dialCtx, dialCancel := context.WithTimeout(viewerCtx, 45*time.Second)
	remoteConn, resp, err := websocket.Dial(dialCtx, remoteWS, &websocket.DialOptions{
		HTTPHeader: header,
		HTTPClient: httpx.WithoutRedirects(&http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}),
	})
	dialCancel()
	// Ensure the response body is drained & closed to avoid leaking resources.
	if resp != nil && resp.Body != nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
	if err != nil {
		slog.ErrorContext(dialCtx, "failed to dial remote websocket", "remoteWs", remoteWS, "err", err, "respStatus", func() int {
			if resp != nil {
				return resp.StatusCode
			}
			return 0
		}())
		_ = clientConn.Close(websocket.StatusBadGateway, "")
		return err
	}
	defer func() { _ = remoteConn.CloseNow() }()
	remoteConn.SetReadLimit(AgentFrameLimit)

	slog.DebugContext(dialCtx, "websocket proxy established", "remoteWs", remoteWS)

	// When either pump ends, close both legs and join the pumps and durable
	// cadence before returning from this viewer lifetime.
	pumpCtx, pumpCancel := context.WithCancel(viewerCtx)
	defer pumpCancel()

	errc := make(chan struct{}, 2)

	// client -> remote
	go func() {
		defer func() { errc <- struct{}{} }()
		for {
			mt, msg, readErr := clientConn.Read(pumpCtx)
			if readErr != nil {
				relayCloseInternal(r.Context(), remoteConn, readErr)
				return
			}
			if writeErr := remoteConn.Write(pumpCtx, mt, msg); writeErr != nil {
				return
			}
		}
	}()

	// remote -> client
	go func() {
		defer func() { errc <- struct{}{} }()
		for {
			mt, msg, readErr := remoteConn.Read(pumpCtx)
			if readErr != nil {
				relayCloseInternal(r.Context(), clientConn, readErr)
				return
			}
			if writeErr := clientConn.Write(pumpCtx, mt, msg); writeErr != nil {
				return
			}
		}
	}()

	checkDone := make(chan struct{})
	go func() {
		defer close(checkDone)
		ticker := sessionlife.NewTicker(pumpCtx, 54*time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-pumpCtx.Done():
				return
			case <-ticker.C:
				if sessionlife.Check(pumpCtx) != nil {
					viewerCancel()
					_ = clientConn.CloseNow()
					_ = remoteConn.CloseNow()
					return
				}
			}
		}
	}()
	<-errc
	pumpCancel()
	_ = clientConn.CloseNow()
	_ = remoteConn.CloseNow()
	<-errc
	<-checkDone
	return nil
}

// relayCloseInternal forwards a peer's close status to the other side of the
// bridge so the terminating reason survives the proxy hop.
func relayCloseInternal(ctx context.Context, conn *websocket.Conn, err error) {
	var ce websocket.CloseError
	if !errors.As(err, &ce) {
		return
	}
	code := ce.Code
	if code == websocket.StatusNoStatusRcvd {
		code = websocket.StatusNormalClosure
	}
	if closeErr := conn.Close(code, ce.Reason); closeErr != nil {
		slog.DebugContext(ctx, "failed to relay websocket close", "status", int(code), "err", closeErr)
	}
}
