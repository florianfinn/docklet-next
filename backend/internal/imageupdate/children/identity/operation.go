// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original operation-scoped daemon provenance; #747 retries a failed operation read once and shares one container list per observation pass.

package identity

import (
	"context"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"sync"
	"time"
)

type operationKey struct{}
type daemonOperation struct {
	client *client.Client
	info   client.SystemInfoResult
	err    error
}

// infoRetryDelay separates the single retry from a failed first daemon read.
var infoRetryDelay = 250 * time.Millisecond

// BeginOperation shares one daemon read with nested checks, never with a later
// operation. A failed read is retried once; every consumer sees the final result.
func BeginOperation(ctx context.Context, c *client.Client) context.Context {
	if op, ok := ctx.Value(operationKey{}).(daemonOperation); ok && op.client == c {
		return ctx
	}
	info, err := c.Info(ctx, client.InfoOptions{})
	if err != nil && ctx.Err() == nil {
		timer := time.NewTimer(infoRetryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
			info, err = c.Info(ctx, client.InfoOptions{})
		}
	}
	return context.WithValue(ctx, operationKey{}, daemonOperation{c, info, err})
}

type containerListKey struct{}
type containerListShare struct {
	mu     sync.Mutex
	client *client.Client
	result *client.ContainerListResult
}

// ShareContainerList lets the sequential reads of one observation pass list
// the daemon's containers once. Readers must not modify the shared result.
func ShareContainerList(ctx context.Context) context.Context {
	if _, ok := ctx.Value(containerListKey{}).(*containerListShare); ok {
		return ctx
	}
	return context.WithValue(ctx, containerListKey{}, &containerListShare{})
}

// ListContainers lists all containers, reusing a pass's earlier successful list
// of the same daemon; a failed list is not shared, so the next read asks again.
func ListContainers(ctx context.Context, c *client.Client) (client.ContainerListResult, error) {
	share, ok := ctx.Value(containerListKey{}).(*containerListShare)
	if !ok {
		return c.ContainerList(ctx, client.ContainerListOptions{All: true})
	}
	share.mu.Lock()
	defer share.mu.Unlock()
	if share.result != nil && share.client == c {
		return *share.result, nil
	}
	listed, err := c.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err == nil {
		share.client, share.result = c, &listed
	}
	return listed, err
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
