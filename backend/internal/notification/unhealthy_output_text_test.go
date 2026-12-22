// Source: docklet-next/issues/901
// Revision: f93a1614fa6f1ec8c0e4ee8a6ac1d8b6be5d0ae2
// Retrieved: 2026-12-20
// License: Apache-2.0
// Deviations: Original healthcheck output and recovery notice text tests.

package notification

import (
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/stretchr/testify/require"
)

// Payloads follow the history producer: output is absent when empty and otherwise one line of at
// most 200 characters.
func TestUnhealthyNoticeShowsHealthcheckOutput(t *testing.T) {
	long := strings.Repeat("x", 150) + " " + strings.Repeat("y", 48) + "…"
	for _, c := range []struct {
		name   string
		output any
		want   []string
	}{
		{"present", "check failed: status 503", []string{"Last check output: check failed: status 503"}},
		{"empty", nil, nil},
		{"empty string", "", nil},
		{"too long", long, []string{"Last check output: " + long}},
		{"multi-line", "first line second line third", []string{"Last check output: first line second line third"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			payload := database.JSON{"host": "Example", "container": "app", "stack": "web", "reason": "health", "minutes": int64(12), "restarts": 0}
			if c.output != nil {
				payload["output"] = c.output
			}
			text := outboxText("container_unhealthy", "Example", payload, "https://docklet.example.com")
			want := append(append([]string{"Container app on Example is unhealthy", "Healthcheck failing for 12 min"}, c.want...), "Open Docklet: https://docklet.example.com/containers")
			require.Equal(t, want, strings.Split(text, "\n"))
		})
	}
}

// A restart-loop notice never carries an output line.
func TestRestartLoopNoticeHasNoOutputLine(t *testing.T) {
	text := outboxText("container_unhealthy", "Example", database.JSON{"container": "app", "reason": "restart-loop", "restarts": 4, "output": "ignored"}, "")
	require.Equal(t, "Container app on Example keeps restarting\n4 restarts in 10 min", text)
}

func TestUnhealthyRecoveryNoticeText(t *testing.T) {
	for _, c := range []struct{ reason, want string }{
		{"health", "Container app on Example is healthy again\nHealthcheck passing again after 15 min"},
		{"restart-loop", "Container app on Example is running again\nRestarting stopped after 15 min"},
	} {
		text := outboxText("container_unhealthy", "Example", database.JSON{"host": "Example", "container": "app", "stack": "web", "reason": c.reason, "outcome": "recovered", "minutes": float64(15)}, "")
		require.Equal(t, c.want, text, c.reason)
		require.NotContains(t, text, "recovered")
	}
}
