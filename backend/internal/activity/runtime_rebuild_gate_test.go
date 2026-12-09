// Source: docklet-next/docs/design/image-drift-and-rebuild.md
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original Rebuild and deploy agent contract gate proofs for M56 (#817).

package activity

import (
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/stretchr/testify/require"
	"testing"
)

// A refused gate certifies that no effect was admitted, so the run settles with that code.
func TestRebuildRefusalIsAGateCode(t *testing.T) {
	require.Equal(t, activitytypes.CodeRebuildUnsupportedAgent, runtimeRefusedGateCode("refused", string(activitytypes.CodeRebuildUnsupportedAgent)))
	require.Empty(t, runtimeRefusedGateCode("refused", "runtime.failed"))
}
