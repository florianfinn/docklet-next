// Source: docklet-next/issues/81
// Revision: 6310cbbb69b086b7dd8e68a2d3431e01b89afbb2
// Retrieved: 2026-10-17
// License: Apache-2.0
// Deviations: Original compatibility boundary; M26 same-version fingerprint boundary; optional-module foundation (#472).

package contract

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAgentCompatibilityAndRecoveryRoutes(t *testing.T) {
	require.True(t, AgentCompatible(AgentHubVersion, AgentHubFingerprint))
	require.True(t, AgentCompatible(31, AgentHubV31Fingerprint))
	require.True(t, ModuleCompatible(31, AgentHubV31Fingerprint))
	require.False(t, AgentCompatible(31, AgentHubFingerprint))
	require.True(t, AgentCompatible(32, AgentHubV32Fingerprint), "1.18.0 agents stay supported")
	require.True(t, ModuleCompatible(32, AgentHubV32Fingerprint))
	require.False(t, AgentCompatible(32, AgentHubFingerprint))
	require.True(t, AgentCompatible(33, AgentHubV33Fingerprint), "1.19.x and 1.20.0 agents stay supported")
	require.True(t, ModuleCompatible(33, AgentHubV33Fingerprint))
	require.False(t, AgentCompatible(33, AgentHubFingerprint))
	require.False(t, ModuleCompatible(33, AgentHubFingerprint))
	require.False(t, AgentCompatible(34, AgentHubV33Fingerprint))
	require.True(t, AgentCompatible(34, AgentHubV34Fingerprint), "1.21.0 agents stay supported")
	require.True(t, ModuleCompatible(34, AgentHubV34Fingerprint))
	require.False(t, AgentCompatible(34, AgentHubFingerprint))
	require.False(t, ModuleCompatible(34, AgentHubFingerprint))
	require.False(t, AgentCompatible(35, AgentHubV34Fingerprint))
	require.True(t, AgentCompatible(35, AgentHubV35Fingerprint), "1.24.1 agents stay supported")
	require.True(t, ModuleCompatible(35, AgentHubV35Fingerprint))
	require.False(t, AgentCompatible(36, AgentHubV35Fingerprint))
	require.True(t, AgentCompatible(20, AgentHubV20Fingerprint), "1.3.0 agents stay supported")
	require.True(t, AgentCompatible(21, AgentHubV21Fingerprint), "1.4.0 agents stay supported")
	require.True(t, ModuleCompatible(21, AgentHubV21Fingerprint), "the module surface is unchanged since v21")
	// F3 (#592): adoption is hub-only, so v22 (1.5.0) agents keep baseline and module requests.
	require.True(t, AgentCompatible(22, AgentHubV22Fingerprint), "1.5.0 agents stay supported")
	require.True(t, ModuleCompatible(22, AgentHubV22Fingerprint), "v23 changes no agent module request")
	require.False(t, AgentCompatible(22, AgentHubFingerprint), "a changed v22 schema is refused")
	require.False(t, ModuleCompatible(23, AgentHubV22Fingerprint), "a changed v23 schema is refused")
	// M41: v24 adds hub-side check plans and names only, so v23 (1.6.0/1.7.0) agents keep every request.
	require.True(t, AgentCompatible(23, AgentHubV23Fingerprint), "1.7.0 agents stay supported")
	require.True(t, ModuleCompatible(23, AgentHubV23Fingerprint), "v24 changes no agent module request")
	require.False(t, AgentCompatible(23, AgentHubFingerprint), "a changed v23 schema is refused")
	require.False(t, ModuleCompatible(24, AgentHubV23Fingerprint), "a changed v24 schema is refused")
	// M44: v25 adds the metadata-loss acknowledgement; the hub never sends it to v24 (1.8.0/1.9.0) agents.
	require.True(t, AgentCompatible(24, AgentHubV24Fingerprint), "1.9.0 agents stay supported")
	require.True(t, ModuleCompatible(24, AgentHubV24Fingerprint), "v24 agents keep every module request")
	require.False(t, AgentCompatible(24, AgentHubFingerprint), "a changed v24 schema is refused")
	require.False(t, ModuleCompatible(25, AgentHubV24Fingerprint), "a changed v25 schema is refused")
	require.False(t, AgentCompatible(21, AgentHubFingerprint))
	require.False(t, AgentCompatible(20, AgentHubFingerprint))
	require.True(t, AgentCompatible(19, AgentHubV19Fingerprint))
	require.False(t, ModuleCompatible(19, AgentHubV19Fingerprint), "M28 changed the proxy module surface")
	require.False(t, AgentCompatible(19, AgentHubFingerprint))
	require.False(t, AgentCompatible(MinimumAgentVersion-1, AgentHubFingerprint))
	require.False(t, AgentCompatible(AgentHubVersion, "different"))
	for _, path := range []string{"/api/health", "/api/app-version", "/api/version", "/api/environments/0/system/upgrade/check"} {
		require.True(t, AgentRecoveryRoute("GET", path))
		require.False(t, AgentRecoveryRoute("DELETE", path))
	}
	require.True(t, AgentRecoveryRoute("HEAD", "/api/environments/0/system/health"))
	require.True(t, AgentRecoveryRoute("POST", "/api/environments/0/system/upgrade"))
	for _, path := range []string{"/api/environments/0/system/upgrade/all", "/api/environments/0/containers", "/api/container-registries/sync", "/api/environments/0/settings"} {
		require.False(t, AgentRecoveryRoute("POST", path))
		require.False(t, AgentRecoveryRoute("GET", path))
	}
}

func TestV8RejectsV7EvenWithCurrentFingerprint(t *testing.T) {
	require.False(t, AgentCompatible(7, AgentHubFingerprint))
}

// Changed schemas at the current v19 boundary must refuse this build.
func TestEarlierV19FingerprintIsRejected(t *testing.T) {
	require.False(t, AgentCompatible(19, "7e7dbc378cf7da65372c3ff4bce98ec958b98e009f481b98b0140c4497d9744a"))
}

// The module version bump must not admit previously rejected v18 schemas.
func TestEarlierV18FingerprintIsRejected(t *testing.T) {
	require.False(t, AgentCompatible(18, "7e7dbc378cf7da65372c3ff4bce98ec958b98e009f481b98b0140c4497d9744a"))
	require.True(t, AgentCompatible(18, AgentHubV18Fingerprint))
}

func TestAttributionContractPreservesReleasedV26(t *testing.T) {
	require.True(t, AgentCompatible(26, AgentHubV26Fingerprint))
	require.True(t, ModuleCompatible(26, AgentHubV26Fingerprint))
	require.False(t, AgentCompatible(26, "different"))
	require.False(t, ModuleCompatible(26, AgentHubFingerprint))
}

func TestBindingPathContractPreservesReleasedV27(t *testing.T) {
	require.True(t, AgentCompatible(27, AgentHubV27Fingerprint))
	require.True(t, ModuleCompatible(27, AgentHubV27Fingerprint))
	require.False(t, AgentCompatible(27, "different"))
	require.False(t, ModuleCompatible(27, AgentHubFingerprint))
}

func TestRebuildAdviceContractPreservesReleasedV28(t *testing.T) {
	require.True(t, AgentCompatible(28, AgentHubV28Fingerprint))
	require.True(t, ModuleCompatible(28, AgentHubV28Fingerprint))
	require.False(t, AgentCompatible(28, "different"))
	require.False(t, ModuleCompatible(28, AgentHubFingerprint))
}
