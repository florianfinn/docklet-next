// Source: docklet-next/issues/765
// Revision: 140446a921e9ecce377a247e5f0d1ad00135a788
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original deterministic web fixture from the real SDK settlement producer.

package activity_test

import (
	"encoding/json"
	"os"
	"testing"

	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/stretchr/testify/require"
)

func healthSkipWebFixture(t *testing.T, waiting, settled map[string]any, warning activitytypes.Message) {
	t.Helper()
	body, err := json.MarshalIndent(map[string]any{
		"waiting": healthSkipWebMetadata(waiting), "settled": healthSkipWebMetadata(settled),
		"warning": map[string]any{"code": warning.Code, "level": warning.Level, "payload": warning.Payload},
	}, "", "  ")
	require.NoError(t, err)
	const header = "// Source: docklet-next/backend/internal/activity/runtime_health_skip_test.go\n// Revision: 140446a921e9ecce377a247e5f0d1ad00135a788\n// Retrieved: 2026-12-04\n// License: Apache-2.0\n// Deviations: Generated SDK producer metadata and warning; dynamic identity and time omitted.\n\nexport const healthSkipFixture = "
	body = append([]byte(header), body...)
	body = append(body, []byte(";\n")...)
	path := "../../../web/src/features/activity/health-skip.fixture.ts"
	if os.Getenv("UPDATE_WEB_FIXTURES") == "1" {
		require.NoError(t, os.WriteFile(path, body, 0644))
	}
	expected, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(expected), string(body), "regenerate with UPDATE_WEB_FIXTURES=1")
}

func healthSkipWebMetadata(metadata map[string]any) map[string]any {
	result := map[string]any{}
	for _, key := range []string{"deployServices", "healthWait"} {
		if value, ok := metadata[key]; ok {
			result[key] = value
		}
	}
	return result
}
