// Source: docklet-next/issues/486
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original streamed snapshot download over the Edge tunnel with credit flow control.

package edge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	moduleDTO "github.com/florianfinn/docklet-next/types/modules"
	"github.com/labstack/echo/v5"
)

const (
	// tunnelCapabilityStreamedDownload: the agent can stream a snapshot download when the hub asks for it.
	tunnelCapabilityStreamedDownload = "volume.backup.download.stream"
	responseStreamMetadataKey        = "response_stream"
	responseCreditMetadataKey        = "response_credit"
	// streamedDownloadWindow stays below the pending response channel's capacity, so in-window frames never
	// reach the overflow drainer and its delivery timeout.
	streamedDownloadWindow int64 = 16
	// streamedDownloadTimeout bounds a download end to end, like the Direct proxy client.
	streamedDownloadTimeout = 30 * time.Minute
)

// streamedDownloadDemandInterval keeps a poll-managed tunnel wanted while a body outlives the demand TTL.
var streamedDownloadDemandInterval = time.Minute

var errStreamedDownloadProtocol = errors.New("edge agent broke the streamed download framing")

type streamedDownloadContextKey struct{}

// StreamedDownloadRequested reports whether the hub asked this tunneled request for a streamed body.
func StreamedDownloadRequested(ctx context.Context) bool {
	requested, _ := ctx.Value(streamedDownloadContextKey{}).(bool)
	return requested
}

func snapshotDownloadRequest(method, path string) bool {
	command, ok := ResolveEdgeCommandName(method, path, false).Get()
	return ok && command == "volume.backup.download"
}

func streamedDownloadMessage(msg *TunnelMessage) bool {
	return msg.Metadata[responseStreamMetadataKey] == "1" && snapshotDownloadRequest(msg.Method, msg.Path)
}

// downloadCredit counts the frames the hub has written to the browser.
type downloadCredit struct {
	mu       sync.Mutex
	consumed int64
	changed  chan struct{}
}

func newDownloadCredit() *downloadCredit { return &downloadCredit{changed: make(chan struct{})} }

func (d *downloadCredit) grant(consumed int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if consumed > d.consumed {
		d.consumed = consumed
		close(d.changed)
		d.changed = make(chan struct{})
	}
}

// wait blocks until frame sequence fits the window.
func (d *downloadCredit) wait(ctx context.Context, sequence int64) error {
	for {
		d.mu.Lock()
		open, changed := sequence < d.consumed+streamedDownloadWindow, d.changed
		d.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if open {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

// creditStreamedDownload consumes credit frames; credit for a finished command is ignored.
func (c *TunnelClient) creditStreamedDownload(conn TunnelConnection, msg *TunnelMessage) bool {
	if msg.Metadata[responseCreditMetadataKey] != "1" {
		return false
	}
	c.runtimeRequestMu.Lock()
	entry := c.runtimeRequests[msg.ID]
	c.runtimeRequestMu.Unlock()
	if entry != nil && entry.conn == conn && entry.credit != nil {
		entry.credit.grant(msg.Sequence)
	}
	return true
}

func (c *TunnelClient) downloadCreditFor(id string) *downloadCredit {
	c.runtimeRequestMu.Lock()
	defer c.runtimeRequestMu.Unlock()
	if entry := c.runtimeRequests[id]; entry != nil {
		return entry.credit
	}
	return nil
}

func (c *TunnelClient) streamedDownloadTimeoutInternal() time.Duration {
	if c.downloadTimeout > 0 {
		return c.downloadTimeout
	}
	return streamedDownloadTimeout
}

// serveStreamedDownload answers one snapshot download with frames. Refusals before the first flush stay one
// complete response; afterwards only an error completion can report a failure.
func (c *TunnelClient) serveStreamedDownload(ctx context.Context, conn TunnelConnection, msg *TunnelMessage, credit *downloadCredit) {
	reqCtx, cancel := context.WithTimeout(context.WithValue(ctx, streamedDownloadContextKey{}, true), c.streamedDownloadTimeoutInternal())
	defer cancel()
	req, err := c.buildLocalHTTPRequest(reqCtx, msg)
	if err != nil {
		c.sendCommandCompleteInternal(conn, msg.ID, http.StatusInternalServerError, "failed to create request")
		return
	}
	w := &streamedDownloadWriter{ctx: reqCtx, conn: conn, id: msg.ID, command: msg.Command, credit: credit, headers: make(http.Header), status: http.StatusOK}
	aborted := c.serveLocalInternal(w, req)
	if err := w.finish(aborted); err != nil {
		slog.WarnContext(ctx, "Streamed snapshot download ended early", "id", msg.ID, "error", err)
	}
}

// streamedDownloadWriter collects small writes into full frames and sends each one only inside the credit window.
type streamedDownloadWriter struct {
	ctx       context.Context
	conn      TunnelConnection
	id        string
	command   string
	credit    *downloadCredit
	headers   http.Header
	status    int
	committed bool
	buffer    bytes.Buffer
	sequence  int64
	err       error
}

func (w *streamedDownloadWriter) Header() http.Header { return w.headers }

func (w *streamedDownloadWriter) WriteHeader(status int) {
	if !w.committed {
		w.status = status
	}
}

func (w *streamedDownloadWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	w.buffer.Write(p)
	for w.buffer.Len() >= defaultCommandChunkSize {
		if err := w.sendFrame(); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (w *streamedDownloadWriter) Flush() {
	if w.err == nil && w.commit() == nil && w.buffer.Len() > 0 {
		_ = w.sendFrame()
	}
}

func (w *streamedDownloadWriter) commit() error {
	if w.committed {
		return nil
	}
	w.committed = true
	w.err = w.conn.Send(&TunnelMessage{ID: w.id, Type: MessageTypeResponse, Status: w.status, Headers: flattenResponseHeadersInternal(w.headers)})
	return w.err
}

func (w *streamedDownloadWriter) sendFrame() error {
	if err := w.commit(); err != nil {
		return err
	}
	if w.err = w.credit.wait(w.ctx, w.sequence); w.err != nil {
		return w.err
	}
	body := bytes.Clone(w.buffer.Next(defaultCommandChunkSize))
	w.err = w.conn.Send(&TunnelMessage{ID: w.id, Type: MessageTypeCommandOutput, Command: w.command, Body: body, Sequence: w.sequence})
	w.sequence++
	return w.err
}

func (w *streamedDownloadWriter) finish(aborted bool) error {
	if !aborted && !w.committed && w.err == nil {
		return w.conn.Send(&TunnelMessage{ID: w.id, Type: MessageTypeCommandComplete, Command: w.command, Status: w.status, Headers: flattenResponseHeadersInternal(w.headers), Body: w.buffer.Bytes()})
	}
	if !aborted && w.err == nil && w.buffer.Len() > 0 {
		_ = w.sendFrame()
	}
	if aborted || w.err != nil {
		failure := errors.Join(w.err, w.conn.Send(&TunnelMessage{ID: w.id, Type: MessageTypeCommandComplete, Command: w.command, Status: http.StatusBadGateway, Error: "streamed response aborted", Streaming: true}))
		if failure == nil {
			failure = http.ErrAbortHandler
		}
		return failure
	}
	return w.conn.Send(&TunnelMessage{ID: w.id, Type: MessageTypeCommandComplete, Command: w.command, Status: w.status, Streaming: true})
}

// streamedDownloadSupported keeps older agents on the buffered, size-capped path.
func streamedDownloadSupported(tunnel *AgentTunnel, method, path string) bool {
	return slices.Contains(tunnel.Capabilities, tunnelCapabilityStreamedDownload) && snapshotDownloadRequest(method, path)
}

// proxyStreamedDownload writes each frame to the browser before it grants the agent credit for another one. Once
// the 200 is committed, only a successful completion ends the body normally; everything else aborts it.
func proxyStreamedDownload(c *echo.Context, tunnel *AgentTunnel, targetPath string, headers map[string]string) error {
	req := c.Request()
	ctx, cancel := context.WithTimeout(req.Context(), streamedDownloadTimeout)
	defer cancel()
	if err := RequireSessionKey(ctx, tunnel); err != nil {
		return writeTunnelProxyFailure(c, ctx, tunnel, err)
	}
	if err := validateConnectedTunnelInternal(tunnel); err != nil {
		return writeTunnelProxyFailure(c, ctx, tunnel, err)
	}
	id := uuid.New().String()
	pending, err := registerPendingRequestInternal(tunnel, id)
	if err != nil {
		return writeTunnelProxyFailure(c, ctx, tunnel, err)
	}
	pending.deliveryMu.Lock()
	pending.onFailure = func() { pending.closeAgent(tunnel, id, MessageTypeCancelRequest) }
	pending.deliveryMu.Unlock()
	completed := false
	defer func() {
		pending.Release()
		tunnel.Pending.CompareAndDelete(id, pending)
		if !completed {
			pending.closeAgent(tunnel, id, MessageTypeCancelRequest)
		}
	}()
	if err := tunnel.Conn.Send(&TunnelMessage{
		ID: id, Type: MessageTypeCommandRequest, Command: "volume.backup.download", Method: req.Method, Path: targetPath,
		Query: req.URL.RawQuery, Headers: headers, TimeoutMillis: int64(streamedDownloadTimeout / time.Millisecond),
		SessionID: tunnel.SessionID, AgentInstance: tunnel.AgentInstance, Metadata: map[string]string{responseStreamMetadataKey: "1"},
	}); err != nil {
		return writeTunnelProxyFailure(c, ctx, tunnel, fmt.Errorf("tunnel request failed: %w", err))
	}
	go keepTunnelDemand(ctx, tunnel.EnvironmentID)

	first, err := nextResponseFrame(ctx, tunnel, pending)
	if err != nil {
		return writeTunnelProxyFailure(c, ctx, tunnel, err)
	}
	if first.Type == MessageTypeCommandComplete {
		completed = true
		if first.Error != "" {
			return writeTunnelProxyFailure(c, ctx, tunnel, errors.New(first.Error))
		}
		return writeTunnelResponse(c, targetPath, first.Status, first.Headers, first.Body)
	}
	if first.Type != MessageTypeResponse || first.Status != http.StatusOK {
		return writeTunnelProxyFailure(c, ctx, tunnel, errStreamedDownloadProtocol)
	}
	w := c.Response()
	responseHeaders := make(http.Header)
	for k, v := range first.Headers {
		responseHeaders.Set(k, v)
	}
	CopyResponseHeaders(responseHeaders, w.Header(), BuildHopByHopHeaders(responseHeaders))
	w.WriteHeader(http.StatusOK)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	completed, err = copyStreamedDownload(ctx, tunnel, pending, id, w)
	if err != nil {
		if req.Context().Err() == nil {
			slog.WarnContext(ctx, "Edge snapshot download ended early", "environmentId", tunnel.EnvironmentID, "error", err)
		}
		panic(http.ErrAbortHandler)
	}
	return nil
}

// copyStreamedDownload reports whether the agent has already ended the command.
func copyStreamedDownload(ctx context.Context, tunnel *AgentTunnel, pending *PendingRequest, id string, w http.ResponseWriter) (bool, error) {
	flusher, _ := w.(http.Flusher)
	for sequence := int64(0); ; {
		frame, err := nextResponseFrame(ctx, tunnel, pending)
		if err != nil {
			return false, err
		}
		switch {
		case frame.Type == MessageTypeCommandComplete && frame.Error == "" && frame.Status == http.StatusOK:
			return true, nil
		case frame.Type == MessageTypeCommandComplete:
			return true, fmt.Errorf("edge agent aborted the download: status %d", frame.Status)
		case frame.Type != MessageTypeCommandOutput || frame.Sequence != sequence:
			return false, errStreamedDownloadProtocol
		}
		if _, err := w.Write(frame.Body); err != nil {
			return false, err
		}
		if flusher != nil {
			flusher.Flush()
		}
		sequence++
		if err := tunnel.Conn.Send(&TunnelMessage{ID: id, Type: MessageTypeFileChunk, Sequence: sequence, Metadata: map[string]string{responseCreditMetadataKey: "1"}}); err != nil {
			return false, err
		}
	}
}

// nextResponseFrame returns received frames in order, also those already queued when the tunnel closes.
func nextResponseFrame(ctx context.Context, tunnel *AgentTunnel, pending *PendingRequest) (*TunnelMessage, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var frame *TunnelMessage
		select {
		case frame = <-pending.ResponseCh:
		default:
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case err := <-pending.failureCh:
				return nil, err
			case frame = <-pending.ResponseCh:
			case <-tunnel.done:
				select {
				case frame = <-pending.ResponseCh:
				default:
					return nil, ErrTunnelConnectionClosed
				}
			}
		}
		if frame != nil && frame.Type != MessageTypeCommandAck {
			return frame, nil
		}
	}
}

func keepTunnelDemand(ctx context.Context, envID string) {
	ticker := time.NewTicker(streamedDownloadDemandInterval)
	defer ticker.Stop()
	for {
		TouchTunnelDemand(envID, DefaultTunnelDemandTTL)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func writeTunnelProxyFailure(c *echo.Context, proxyCtx context.Context, tunnel *AgentTunnel, err error) error {
	slog.ErrorContext(proxyCtx, "Edge tunnel proxy failed", "environmentId", tunnel.EnvironmentID, "error", err)
	if proxyCtx.Err() != nil {
		return c.JSON(http.StatusGatewayTimeout, map[string]any{"success": false, "code": "agent.unavailable", "error": "request timed out"})
	}
	return c.JSON(http.StatusBadGateway, map[string]any{"success": false, "code": "agent.unavailable", "error": "failed to proxy request through tunnel"})
}

func writeTunnelResponse(c *echo.Context, targetPath string, status int, headers map[string]string, body []byte) error {
	if remenv.AgentAuthRejected(status) && !moduleDTO.DisabledRefusal(status, targetPath, body) {
		return c.JSON(http.StatusBadGateway, map[string]any{"success": false, "code": remenv.ClassifyAgentRefusal(status, body)})
	}
	responseHeaders := make(http.Header)
	for k, v := range headers {
		responseHeaders.Set(k, v)
	}
	CopyResponseHeaders(responseHeaders, c.Response().Header(), BuildHopByHopHeaders(responseHeaders))
	return c.Blob(status, headers["Content-Type"], body)
}
