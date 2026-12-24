// Source: docklet-next/issues/486
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original real WebSocket and gRPC proofs for streamed snapshot downloads (break map E1-E15).

package edge

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

const downloadPath = "/api/environments/0/volumes/backups/example/download"

var edgeTransports = []string{EdgeTransportWebSocket, EdgeTransportGRPC}

type downloadRig struct {
	*deliveryHarness
	hub *httptest.Server
}

// newDownloadRig puts the production hub proxy in front of a real tunnel whose agent serves download.
func newDownloadRig(t *testing.T, transport string, download http.HandlerFunc) *downloadRig {
	t.Helper()
	r := &downloadRig{deliveryHarness: newDeliveryHarnessWith(t, transport, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == downloadPath {
			download(w, req)
			return
		}
		_, _ = w.Write([]byte("complete"))
	}))}
	router := echo.New()
	router.Any("/*", func(c *echo.Context) error { return ProxyHTTPRequest(c, r.tunnel, c.Request().URL.Path) })
	r.hub = httptest.NewServer(router)
	t.Cleanup(r.hub.Close)
	return r
}

func (r *downloadRig) get(t *testing.T, ctx context.Context, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.hub.URL+path, nil)
	require.NoError(t, err)
	response, err := r.hub.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

func (r *downloadRig) pending(t *testing.T) (string, *PendingRequest) {
	t.Helper()
	var id string
	var pending *PendingRequest
	require.Eventually(t, func() bool {
		r.tunnel.Pending.Range(func(key, value any) bool {
			id, pending = key.(string), value.(*PendingRequest)
			return false
		})
		return pending != nil
	}, 3*time.Second, time.Millisecond)
	return id, pending
}

func (r *downloadRig) requireAgentIdle(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		r.client.runtimeRequestMu.Lock()
		defer r.client.runtimeRequestMu.Unlock()
		return len(r.client.runtimeRequests) == 0
	}, 3*time.Second, time.Millisecond, "agent keeps no finished download")
}

func (r *downloadRig) controlsOf(id string, kind TunnelMessageType) int {
	count := 0
	for {
		select {
		case msg := <-r.agent.controls:
			if msg.ID == id && msg.Type == kind {
				count++
			}
		default:
			return count
		}
	}
}

func onTransports(t *testing.T, run func(t *testing.T, transport string)) {
	for _, transport := range edgeTransports {
		t.Run(transport, func(t *testing.T) { run(t, transport) })
	}
}

// E1: the header and the first flushed bytes arrive while the producer still works.
func TestStreamedDownloadCommitsBeforeTheProducerEnds(t *testing.T) {
	onTransports(t, func(t *testing.T, transport string) {
		release := make(chan struct{})
		r := newDownloadRig(t, transport, func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/x-gzip")
			_, _ = io.WriteString(w, "head")
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-req.Context().Done():
			}
			_, _ = io.WriteString(w, "tail")
		})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		response := r.get(t, ctx, downloadPath)
		require.Equal(t, http.StatusOK, response.StatusCode)
		require.Equal(t, "application/x-gzip", response.Header.Get("Content-Type"))
		require.Empty(t, response.Header.Get("Content-Length"))
		head := make([]byte, 4)
		_, err := io.ReadFull(response.Body, head)
		require.NoError(t, err)
		require.Equal(t, "head", string(head))
		close(release)
		tail, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, "tail", string(tail))
		r.requireAgentIdle(t)
	})
}

// E2, E14: a browser that pauses longer than the delivery timeout holds the producer at the window instead of failing,
// and other requests on the same tunnel keep working.
func TestStreamedDownloadSlowBrowserHoldsTheProducer(t *testing.T) {
	onTransports(t, func(t *testing.T, transport string) {
		const pieces, piece = 1024, 64 << 10
		var written atomic.Int64
		content := func(i int) []byte { return bytes.Repeat([]byte{byte(i), byte(i >> 8)}, piece/2) }
		r := newDownloadRig(t, transport, func(w http.ResponseWriter, _ *http.Request) {
			w.(http.Flusher).Flush()
			for i := range pieces {
				if _, err := w.Write(content(i)); err != nil {
					panic(http.ErrAbortHandler)
				}
				written.Add(piece)
			}
		})
		response := r.get(t, t.Context(), downloadPath)
		_, pending := r.pending(t)
		time.Sleep(streamDeliveryTimeout + 500*time.Millisecond)
		held := written.Load()
		require.Less(t, held, int64(pieces*piece), "producer waits for credit")
		time.Sleep(200 * time.Millisecond)
		require.Equal(t, held, written.Load(), "producer stays held")
		pending.deliveryMu.Lock()
		require.Nil(t, pending.drainerDone, "in-window frames never reach the overflow drainer")
		pending.deliveryMu.Unlock()
		probe, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		other, err := io.ReadAll(r.get(t, probe, "/api/environments/0/images").Body)
		require.NoError(t, err)
		require.Equal(t, "complete", string(other))
		buffer := make([]byte, piece)
		for i := range pieces {
			_, err := io.ReadFull(response.Body, buffer)
			require.NoError(t, err)
			require.True(t, bytes.Equal(content(i), buffer), "piece %d arrives unchanged", i)
		}
		rest, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Empty(t, rest)
		r.requireAgentIdle(t)
	})
}

// E3: a body above the buffered 512 MiB cap completes.
func TestStreamedDownloadHasNoSizeCap(t *testing.T) {
	const size = 520 << 20
	r := newDownloadRig(t, EdgeTransportWebSocket, func(w http.ResponseWriter, _ *http.Request) {
		block := make([]byte, 1<<20)
		for range size >> 20 {
			if _, err := w.Write(block); err != nil {
				panic(http.ErrAbortHandler)
			}
		}
	})
	n, err := io.Copy(io.Discard, r.get(t, t.Context(), downloadPath).Body)
	require.NoError(t, err)
	require.Equal(t, int64(size), n)
}

// E4: a failure after the 200 never ends like a complete body.
func TestStreamedDownloadAbortReachesTheBrowser(t *testing.T) {
	onTransports(t, func(t *testing.T, transport string) {
		r := newDownloadRig(t, transport, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "partial")
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		})
		response := r.get(t, t.Context(), downloadPath)
		require.Equal(t, http.StatusOK, response.StatusCode)
		_, err := io.ReadAll(response.Body)
		require.Error(t, err)
		r.requireAgentIdle(t)
	})
}

// E5, E6: a missing frame and a tunnel that closes mid-body abort the browser body; a gap cancels the agent once.
func TestStreamedDownloadBrokenFramesAbort(t *testing.T) {
	for _, kind := range []string{"gap", "closed"} {
		t.Run(kind, func(t *testing.T) {
			onTransports(t, func(t *testing.T, transport string) {
				r := newDownloadRig(t, transport, func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() })
				go func() {
					id, _ := r.pending(t)
					_ = r.agent.Send(&TunnelMessage{ID: id, Type: MessageTypeResponse, Status: 200, Headers: map[string]string{"Content-Type": "application/x-gzip"}})
					_ = r.agent.Send(&TunnelMessage{ID: id, Type: MessageTypeCommandOutput, Body: []byte("first")})
				}()
				response := r.get(t, t.Context(), downloadPath)
				first := make([]byte, 5)
				_, err := io.ReadFull(response.Body, first)
				require.NoError(t, err)
				id, _ := r.pending(t)
				if kind == "gap" {
					r.send(t, &TunnelMessage{ID: id, Type: MessageTypeCommandOutput, Body: []byte("third"), Sequence: 2})
					r.send(t, &TunnelMessage{ID: id, Type: MessageTypeCommandComplete, Status: 200, Streaming: true})
				} else {
					require.NoError(t, r.tunnel.CloseWithReason("synthetic close"))
				}
				rest, err := io.ReadAll(response.Body)
				require.Error(t, err)
				require.Empty(t, rest)
				if kind == "gap" {
					r.requireAgentIdle(t)
					require.Equal(t, 1, r.controlsOf(id, MessageTypeCancelRequest))
				}
			})
		})
	}
}

// E7: a browser that leaves while the producer waits for credit cancels the agent request.
func TestStreamedDownloadBrowserCancelReleasesTheProducer(t *testing.T) {
	onTransports(t, func(t *testing.T, transport string) {
		ended := make(chan error, 1)
		r := newDownloadRig(t, transport, func(w http.ResponseWriter, _ *http.Request) {
			w.(http.Flusher).Flush()
			for {
				if _, err := w.Write(make([]byte, 1<<20)); err != nil {
					ended <- err
					panic(http.ErrAbortHandler)
				}
			}
		})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r.get(t, ctx, downloadPath)
		id, _ := r.pending(t)
		time.Sleep(300 * time.Millisecond)
		cancel()
		select {
		case err := <-ended:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(3 * time.Second):
			t.Fatal("producer still waits for credit")
		}
		r.requireAgentIdle(t)
		require.Equal(t, 1, r.controlsOf(id, MessageTypeCancelRequest))
	})
}

// E8: refusals before the first byte keep their status and body; agent credential refusals stay a gateway error.
func TestStreamedDownloadRefusalsStayTyped(t *testing.T) {
	onTransports(t, func(t *testing.T, transport string) {
		for status, want := range map[int]int{404: 404, 409: 409, 503: 503, 504: 504, 401: 502} {
			r := newDownloadRig(t, transport, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"code":"volume.backup.example"}`)
			})
			response := r.get(t, t.Context(), downloadPath)
			require.Equal(t, want, response.StatusCode)
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			if want == status {
				require.Equal(t, "application/problem+json", response.Header.Get("Content-Type"))
				require.Equal(t, `{"code":"volume.backup.example"}`, string(body))
			}
			r.requireAgentIdle(t)
		}
	})
}

// E9, E10: without the agent capability or without the hub's request the agent serves the buffered path.
func TestStreamedDownloadNeedsBothSides(t *testing.T) {
	onTransports(t, func(t *testing.T, transport string) {
		requested := make(chan bool, 1)
		r := newDownloadRig(t, transport, func(w http.ResponseWriter, req *http.Request) {
			requested <- StreamedDownloadRequested(req.Context())
			_, _ = io.WriteString(w, "archive")
		})
		require.Contains(t, r.tunnel.Capabilities, tunnelCapabilityStreamedDownload)
		result, err := DefaultCommandClient.Execute(t.Context(), r.tunnel, &CommandRequest{Method: http.MethodGet, Path: downloadPath})
		require.NoError(t, err)
		require.Equal(t, "archive", string(result.Body))
		require.False(t, <-requested, "an older hub does not ask")

		_ = r.get(t, t.Context(), downloadPath)
		require.True(t, <-requested)

		r.tunnel.Capabilities = slices.DeleteFunc(slices.Clone(r.tunnel.Capabilities), func(c string) bool { return c == tunnelCapabilityStreamedDownload })
		body, err := io.ReadAll(r.get(t, t.Context(), downloadPath).Body)
		require.NoError(t, err)
		require.Equal(t, "archive", string(body))
		require.False(t, <-requested, "an older agent is not asked")
	})
}

// E11: the poll demand is renewed while the body streams.
func TestStreamedDownloadKeepsThePollDemand(t *testing.T) {
	previous := streamedDownloadDemandInterval
	streamedDownloadDemandInterval = 5 * time.Millisecond
	release := make(chan struct{})
	r := newDownloadRig(t, EdgeTransportWebSocket, func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
		<-release
	})
	t.Cleanup(func() { streamedDownloadDemandInterval = previous })
	response := r.get(t, t.Context(), downloadPath)
	expired := func() bool {
		return GetDemandRegistry().DesiredStatus(r.tunnel.EnvironmentID, true, time.Now()) == TunnelStatusIdle
	}
	TouchTunnelDemand(r.tunnel.EnvironmentID, time.Nanosecond)
	require.Eventually(t, func() bool { return !expired() }, time.Second, time.Millisecond, "demand renewed")
	close(release)
	_, err := io.ReadAll(response.Body)
	require.NoError(t, err)
}

// E12: the download outlives the ordinary request limit; ordinary cancelable commands and the download's own limit hold.
func TestStreamedDownloadHasItsOwnTimeLimit(t *testing.T) {
	onTransports(t, func(t *testing.T, transport string) {
		r := newDownloadRig(t, transport, func(w http.ResponseWriter, req *http.Request) {
			if !StreamedDownloadRequested(req.Context()) {
				<-req.Context().Done()
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-req.Context().Done():
				panic(http.ErrAbortHandler)
			case <-time.After(400 * time.Millisecond):
			}
			_, _ = io.WriteString(w, "late")
		})
		r.client.requestTimeout = 100 * time.Millisecond
		body, err := io.ReadAll(r.get(t, t.Context(), downloadPath).Body)
		require.NoError(t, err)
		require.Equal(t, "late", string(body))
		var limit int64
		for limit == 0 {
			if msg := <-r.agent.controls; msg.Type == MessageTypeCommandRequest {
				limit = msg.TimeoutMillis
			}
		}
		require.Equal(t, (30 * time.Minute).Milliseconds(), limit)

		ordinary, err := DefaultCommandClient.Execute(t.Context(), r.tunnel, &CommandRequest{Method: http.MethodGet, Path: downloadPath})
		require.NoError(t, err)
		require.Equal(t, http.StatusGatewayTimeout, ordinary.Status)

		r.client.downloadTimeout = 50 * time.Millisecond
		_, err = io.ReadAll(r.get(t, t.Context(), downloadPath).Body)
		require.Error(t, err)
	})
}

// E13: an agent that ignores the window loses only this request; stream metadata on another command changes nothing.
func TestStreamedDownloadRogueAgentIsContained(t *testing.T) {
	r := newDownloadRig(t, EdgeTransportWebSocket, func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() })
	go func() {
		id, _ := r.pending(t)
		_ = r.agent.Send(&TunnelMessage{ID: id, Type: MessageTypeResponse, Status: 200})
	}()
	response := r.get(t, t.Context(), downloadPath)
	id, pending := r.pending(t)
	for sequence := range int64(600) {
		r.send(t, &TunnelMessage{ID: id, Type: MessageTypeCommandOutput, Body: make([]byte, defaultCommandChunkSize), Sequence: sequence})
	}
	require.Eventually(t, pending.deliveryFailed, 8*time.Second, time.Millisecond)
	require.LessOrEqual(t, r.tunnel.overflowBytes.Load(), requestOverflowLimit)
	other, err := io.ReadAll(r.get(t, t.Context(), "/api/environments/0/images").Body)
	require.NoError(t, err)
	require.Equal(t, "complete", string(other))
	_, err = io.ReadAll(response.Body)
	require.Error(t, err)

	require.False(t, streamedDownloadMessage(&TunnelMessage{Method: http.MethodGet, Path: "/api/environments/0/images", Metadata: map[string]string{responseStreamMetadataKey: "1"}}))
}

// E15: credit for a finished or unknown command is ignored and never touches a request-body transfer with that ID.
func TestStreamedDownloadLateCreditIsIgnored(t *testing.T) {
	bodies := make(chan string, 1)
	client := NewTunnelClient(&Config{}, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		bodies <- string(body)
	}))
	conn := &queuedConn{abortTestConn: abortTestConn{}, queue: []*TunnelMessage{
		{ID: "command", Type: MessageTypeCommandRequest, Command: "image.pull", Method: http.MethodPost, Path: "/api/environments/0/images/pull", Metadata: map[string]string{bodyTransferMetadataKey: "transfer"}},
		{ID: "transfer", Type: MessageTypeFileChunk, Sequence: 7, Metadata: map[string]string{responseCreditMetadataKey: "1"}},
		{ID: "transfer", Type: MessageTypeFileChunk, Body: []byte("payload"), EOF: true},
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var workers sync.WaitGroup
	require.ErrorIs(t, client.messageLoop(ctx, conn, &workers), io.EOF)
	workers.Wait()
	select {
	case body := <-bodies:
		require.Equal(t, "payload", body)
	default:
		t.Fatalf("transfer was dropped: %+v", conn.sent)
	}
}

type queuedConn struct {
	abortTestConn
	queue []*TunnelMessage
}

func (c *queuedConn) Receive() (*TunnelMessage, error) {
	if len(c.queue) == 0 {
		return nil, io.EOF
	}
	msg := c.queue[0]
	c.queue = c.queue[1:]
	return msg, nil
}

// Small producer writes travel as full frames, so the window bounds bytes and not write calls.
func TestStreamedDownloadCollectsSmallWrites(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	conn := &abortTestConn{}
	w := &streamedDownloadWriter{ctx: ctx, conn: conn, credit: newDownloadCredit(), headers: make(http.Header), status: http.StatusOK}
	small := []byte(strings.Repeat("x", 240))
	for range 2 * defaultCommandChunkSize / 240 {
		_, err := w.Write(small)
		require.NoError(t, err)
	}
	require.NoError(t, w.finish(false))
	require.Len(t, conn.sent, 4, "response, two frames, completion")
}
