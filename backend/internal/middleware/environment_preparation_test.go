// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 classifier proof for preparation progress paths.

package middleware

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The hub answers the preparation read itself; the agent progress receiver is
// never reachable through the environment proxy.
func TestPreparationPathsStayOnTheHub(t *testing.T) {
	assert.True(t, isManagementPathInternal(http.MethodGet, "/updater/projects/example-stack/update-preparation/0b7c6f2e-5d1a-4c3b-9a8e-1f2d3c4b5a69"))
	assert.True(t, isManagementPathInternal(http.MethodGet, "/runtime-target/progress/0b7c6f2e-5d1a-4c3b-9a8e-1f2d3c4b5a69"))
	assert.False(t, isManagementPathInternal(http.MethodGet, "/updater/projects/example-stack/update-eligibility"))
	assert.False(t, isManagementPathInternal(http.MethodGet, "/updater/projects/example-stack/update-preparation"))
}
