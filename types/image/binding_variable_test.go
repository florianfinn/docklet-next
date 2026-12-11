// Source: docklet-next/issues/840
// Revision: b63a1241bbfbfbbe61c22bef2b959a78efe2667e
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original optional binding metadata wire compatibility tests.

package image

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestVariableBindingJSON(t *testing.T) {
	expected := Binding{Scope: "service", Service: "app", Reason: "variable-reference", Variable: "V", Path: ".env", Shape: "tag", TargetValue: "1.2.3", SharedWith: []string{"worker"}}
	raw, err := json.Marshal(expected)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"shape":"tag"`)
	require.Contains(t, string(raw), `"targetValue":"1.2.3"`)
	require.Contains(t, string(raw), `"sharedWith":["worker"]`)
	var actual Binding
	require.NoError(t, json.Unmarshal(raw, &actual))
	require.Equal(t, expected, actual)
	require.NoError(t, json.Unmarshal([]byte(`{"scope":"service","reason":"variable-reference","variable":"V"}`), &actual))
	var legacy Binding
	require.NoError(t, json.Unmarshal([]byte(`{"scope":"service","reason":"variable-reference","variable":"V"}`), &legacy))
	require.Empty(t, legacy.Shape)
	require.Empty(t, legacy.SharedWith)
	require.Empty(t, legacy.TargetValue)
}
