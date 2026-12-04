// Source: docklet-next/issues/765
// Revision: 7f2b85eccf3c79af1fa8795a456e7497628c36bb
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original frozen predecessor compatibility proof.
package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
)

func TestHealthWaitContractBoundaryV30(t *testing.T) {
	old, err := os.ReadFile("testdata/agent-hub-v29.json")
	require.NoError(t, err)
	digest := sha256.Sum256(old)
	require.Equal(t, AgentHubV29Fingerprint, hex.EncodeToString(digest[:]))
	require.Equal(t, 30, AgentHubVersion)
	require.Equal(t, 18, MinimumAgentVersion)
	require.True(t, AgentCompatible(29, AgentHubV29Fingerprint))
	require.True(t, ModuleCompatible(29, AgentHubV29Fingerprint))
	require.False(t, AgentCompatible(29, AgentHubFingerprint))
	require.False(t, ModuleCompatible(29, AgentHubFingerprint))
}
