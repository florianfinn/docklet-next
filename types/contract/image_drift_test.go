// Source: docklet-next/docs/design/image-drift-and-rebuild.md
// Revision: 3141b24b01cae3b0ca23ea0a12e9f2d32163f353
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original contract boundary test for M56 (#816, #817).

package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImageDriftContractBoundaryV31(t *testing.T) {
	old, err := os.ReadFile("testdata/agent-hub-v30.json")
	require.NoError(t, err)
	digest := sha256.Sum256(old)
	require.Equal(t, AgentHubV30Fingerprint, hex.EncodeToString(digest[:]))
	require.Equal(t, 32, AgentHubVersion)
	require.True(t, AgentCompatible(30, AgentHubV30Fingerprint))
	require.True(t, ModuleCompatible(30, AgentHubV30Fingerprint))
	require.False(t, AgentCompatible(30, AgentHubFingerprint))
	require.False(t, ModuleCompatible(30, AgentHubFingerprint))

	current, err := os.ReadFile("testdata/agent-hub-v32.json")
	require.NoError(t, err)
	for _, code := range []string{"compose.image-drift", "deploy.rebuild-unsupported-agent"} {
		require.True(t, strings.Contains(string(current), `"`+code+`"`), code)
		require.False(t, strings.Contains(string(old), `"`+code+`"`), code)
	}
}
