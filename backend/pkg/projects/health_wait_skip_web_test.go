// Source: docklet-next/issues/765
// Revision: 140446a921e9ecce377a247e5f0d1ad00135a788
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original deterministic web fixture from the real SDK settlement producer.

package projects

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

func TestHealthWaitSkipWebLists(t *testing.T) {
	h, _ := readySkip(t)
	h.expect("starting", "warming", "Container starting")
	h.observe("starting", &container.State{Status: container.StateRunning, Health: &container.Health{Status: container.Starting}}, false)
	h.expect("oneshot", "migration", "Container oneshot")
	h.observe("oneshot", &container.State{Status: container.StateRunning}, true)
	h.expect("pending", "app", "Container pending")
	require.Equal(t, "accepted", h.Request())
	body, err := json.MarshalIndent(h.Params(), "", "  ")
	require.NoError(t, err)
	const header = "// Source: docklet-next/backend/pkg/projects/health_wait_skip_web_test.go\n// Revision: 140446a921e9ecce377a247e5f0d1ad00135a788\n// Retrieved: 2026-12-04\n// License: Apache-2.0\n// Deviations: Generated frozen lists from the real wait state machine.\n\nexport const healthSkipLists = "
	body = append([]byte(header), body...)
	body = append(body, []byte(";\n")...)
	path := "../../../web/src/features/activity/health-skip-lists.fixture.ts"
	if os.Getenv("UPDATE_WEB_FIXTURES") == "1" {
		require.NoError(t, os.WriteFile(path, body, 0644))
	}
	expected, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(expected), string(body))
}
