// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 setEnvWrite capability descriptor proofs.

package activity

import (
	"testing"

	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/stretchr/testify/require"
)

// B6.16: the descriptor the web reads follows the server rule for operators and simple users.
func TestSetEnvWriteCapability(t *testing.T) {
	update := &authz.PermissionSet{PerEnv: map[string]map[string]struct{}{"example": {authz.PermProjectsUpdate: {}}}}
	read := &authz.PermissionSet{PerEnv: map[string]map[string]struct{}{"example": {authz.PermProjectsRead: {}}}}
	require.True(t, authoringDescriptorInternal(t, update, "stack", "example~p1", "setEnvWrite"))
	require.False(t, authoringDescriptorInternal(t, read, "stack", "example~p1", "setEnvWrite"))
	require.False(t, authoringDescriptorInternal(t, update, "host", "example", "setEnvWrite"))
	require.False(t, authoringDescriptorInternal(t, update, "stack", "other~p1", "setEnvWrite"))
	for level, want := range map[string]bool{"full": true, "restricted": false} {
		simple := authz.NewPermissionSet()
		simple.UserID = "viewer"
		simple.Assignments = []user.AppAssignment{{EnvironmentID: "example", ProjectID: "p1", Level: level}}
		require.Equal(t, want, authoringDescriptorInternal(t, simple, "stack", "example~p1", "setEnvWrite"), level)
	}
}
