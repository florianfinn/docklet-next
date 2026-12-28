// Source: getarcaneapp/kit/builds/pkg/docker/buildkit.go
// Revision: 83d91f19f60b2967cc85c46161c98203e80e4989
// Retrieved: 2026-10-13
// License: BSD-3-Clause AND Apache-2.0
// Deviations: The session dial ends with its context.

package docker

import (
	"context"
	"net"

	bkclient "github.com/moby/buildkit/client"
	"github.com/moby/buildkit/session"
	"github.com/moby/moby/client"
)

/*
This code is adapted from:
https://github.com/moby/moby/blob/v28.5.2/client/buildkit/buildkit.go

Original source: moby/moby
License: Apache-2.0 (https://github.com/moby/moby/blob/v28.5.2/LICENSE)

Changes for Arcane: package name and client import path adjusted.
*/

// ClientOpts returns a list of buildkit client options which allows the
// caller to create a buildkit client which will connect to the buildkit
// API provided by the daemon. These options can be passed to [bkclient.New].
//
// Example:
//
//	bkclient.New(ctx, "", ClientOpts(c)...)
func ClientOpts(c client.HijackDialer) []bkclient.ClientOpt {
	return []bkclient.ClientOpt{
		bkclient.WithSessionDialer(SessionDialer(c)),
		bkclient.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return c.DialHijack(ctx, "/grpc", "h2c", nil)
		}),
	}
}

// SessionDialer returns a BuildKit session dialer backed by the Docker API.
func SessionDialer(c client.HijackDialer) session.Dialer {
	return func(ctx context.Context, proto string, meta map[string][]string) (net.Conn, error) {
		type dialed struct {
			conn net.Conn
			err  error
		}
		result := make(chan dialed, 1)
		go func() {
			conn, err := c.DialHijack(ctx, "/session", proto, meta)
			result <- dialed{conn, err}
		}()
		select {
		case got := <-result:
			return got.conn, got.err
		case <-ctx.Done():
			// Docker clients before v0.6.2 do not watch the context while they wait for the daemon.
			go func() {
				if got := <-result; got.conn != nil {
					_ = got.conn.Close()
				}
			}()
			return nil, ctx.Err()
		}
	}
}
