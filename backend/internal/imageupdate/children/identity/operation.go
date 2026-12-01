// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original operation-scoped daemon provenance.

package identity

import (
	"context"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

type operationKey struct{}
type daemonOperation struct {
	client *client.Client
	info   client.SystemInfoResult
	err    error
}

// BeginOperation shares one daemon read with nested checks, never with a later operation.
func BeginOperation(ctx context.Context, c *client.Client) context.Context {
	if op, ok := ctx.Value(operationKey{}).(daemonOperation); ok && op.client == c {
		return ctx
	}
	info, err := c.Info(ctx, client.InfoOptions{})
	return context.WithValue(ctx, operationKey{}, daemonOperation{c, info, err})
}
func operationInfo(ctx context.Context, c *client.Client) (client.SystemInfoResult, error) {
	if op, ok := ctx.Value(operationKey{}).(daemonOperation); ok && op.client == c {
		return op.info, op.err
	}
	return c.Info(ctx, client.InfoOptions{})
}

// RegistrySource retains caller evidence on classic, older and unknown daemons.
func RegistrySource(ctx context.Context, c *client.Client, img image.InspectResponse, evidence bool) bool {
	if ProvenanceRequired(ctx, c) {
		return evidence && img.Identity != nil && len(img.Identity.Pull) > 0
	}
	return evidence
}

// ProvenanceRequired identifies the daemon/API pair that exposes verified pull origins.
func ProvenanceRequired(ctx context.Context, c *client.Client) bool {
	info, err := operationInfo(ctx, c)
	if err == nil && apiAtLeast(c.ClientVersion(), 53) {
		for _, status := range info.Info.DriverStatus {
			if status[0] == "driver-type" && status[1] == "io.containerd.snapshotter.v1" {
				return true
			}
		}
	}
	return false
}
