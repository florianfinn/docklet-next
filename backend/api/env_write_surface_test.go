// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 env-write label surface parity across hub, agents, Edge allowlist and access routes.

package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/access"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/stretchr/testify/require"
)

// B6.16: hub, Direct and Edge agents serve the route; the Edge allowlist and the
// pre-forwarding access routes name it.
func TestEnvWriteRouteSurfaceParity(t *testing.T) {
	const path = "/environments/{id}/projects/{projectId}/env-write"
	for _, mode := range []*config.Config{{}, {AgentMode: true}, {EdgeAgent: true}} {
		spec := setupAPIForSpecMode(mode)
		item := spec.OpenAPI().Paths[path]
		require.NotNil(t, item, "%+v", mode)
		require.NotNil(t, item.Put)
		require.Equal(t, "set-project-env-write", item.Put.OperationID)
		require.Contains(t, item.Put.Responses, "409")
		require.Contains(t, item.Put.Responses, "422")
	}
	actual := "/api/environments/0/projects/example/env-write"
	command, ok := edge.ResolveEdgeCommandName(http.MethodPut, actual, false).Get()
	require.True(t, ok)
	require.Equal(t, "project.env_write", command)
	require.True(t, edge.ValidateEdgeCommand(command, http.MethodPut, actual, false))
	require.True(t, slices.Contains(access.Routes, access.Route{Method: "PUT", Path: path, Operation: "set-project-env-write"}))
}
