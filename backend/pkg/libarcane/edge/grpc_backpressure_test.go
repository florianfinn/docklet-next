// Source: docklet-next/docs/design/edge-threat-review.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original flow control check for the shared HTTP and gRPC listener.

package edge

import (
	"context"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	tunnelpb "github.com/florianfinn/docklet-next/backend/proto/tunnel/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type stalledTunnelService struct {
	tunnelpb.UnimplementedTunnelServiceServer
	release chan struct{}
}

func (s *stalledTunnelService) Connect(tunnelpb.TunnelService_ConnectServer) error {
	<-s.release
	return nil
}

// The hub serves the tunnel through grpc.Server.ServeHTTP. A peer that sends faster than the hub
// reads must be held back instead of filling hub memory.
func TestGRPCTunnelHoldsBackASenderTheHubDoesNotRead(t *testing.T) {
	service := &stalledTunnelService{release: make(chan struct{})}
	grpcServer := grpc.NewServer(grpc.MaxRecvMsgSize(maxGRPCTunnelMessageSize))
	tunnelpb.RegisterTunnelServiceServer(grpcServer, service)
	var protocols http.Protocols
	protocols.SetUnencryptedHTTP2(true)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := &http.Server{Handler: grpcServer, Protocols: &protocols, ReadHeaderTimeout: time.Second}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	t.Cleanup(func() { close(service.release) })

	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := tunnelpb.NewTunnelServiceClient(conn).Connect(ctx)
	require.NoError(t, err)

	const messages = 64
	var sent atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		event := &tunnelpb.AgentMessage{Payload: &tunnelpb.AgentMessage_Event{Event: &tunnelpb.EventLog{Description: string(make([]byte, 1<<20))}}}
		for range messages {
			if stream.Send(event) != nil {
				return
			}
			sent.Add(1)
		}
	}()
	select {
	case <-done:
		t.Fatalf("the hub accepted %d MiB that it never read", sent.Load())
	case <-time.After(2 * time.Second):
	}
	require.Less(t, sent.Load(), int64(messages/2))
	cancel()
	<-done
}
