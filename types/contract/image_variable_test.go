// Source: docklet-next/issues/840
// Revision: b63a1241bbfbfbbe61c22bef2b959a78efe2667e
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original variable binding schema and released contract compatibility assertions.

package contract

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
)

func TestImageVariableBindingContractV32(t *testing.T) {
	raw, err := os.ReadFile("../../api/openapi.json")
	require.NoError(t, err)
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum                []any
					MaxLength, MaxItems int
				}
				Required []string
			}
		}
	}
	require.NoError(t, json.Unmarshal(raw, &spec))
	binding := spec.Components.Schemas["ImageBinding"]
	require.Equal(t, []any{"whole", "tag"}, binding.Properties["shape"].Enum)
	require.Equal(t, 512, binding.Properties["targetValue"].MaxLength)
	require.Equal(t, 8, binding.Properties["sharedWith"].MaxItems)
	for _, reason := range []string{"variable-shape", "variable-external", "variable-shared"} {
		require.Contains(t, binding.Properties["reason"].Enum, reason)
	}
	require.ElementsMatch(t, []string{"scope", "reason"}, binding.Required)
	require.True(t, AgentCompatible(31, AgentHubV31Fingerprint))
	require.True(t, ModuleCompatible(31, AgentHubV31Fingerprint))
}
