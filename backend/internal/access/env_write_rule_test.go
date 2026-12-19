// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 env-write label route decision for simple users.

package access

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// B6.13: the label edit is a full-assignment write of one project.
func TestEnvWriteRouteNeedsFullAssignment(t *testing.T) {
	op, env, params := Match("PUT", "/api/environments/0/projects/project-uuid/env-write")
	require.Equal(t, "set-project-env-write", op)
	require.Equal(t, "0", env)
	require.Equal(t, "project-uuid", params.ProjectID)
	ctx := t.Context()
	require.Equal(t, Allow, Decide(ctx, testPrincipal("full"), op, env, params))
	require.Equal(t, FullRequired, Decide(ctx, testPrincipal("restricted"), op, env, params))
	require.Equal(t, NotFound, Decide(ctx, testPrincipal("full"), op, env, Params{ProjectID: "other-uuid"}))
}
