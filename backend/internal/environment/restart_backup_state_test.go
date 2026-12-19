// Source: docklet-next/issues/885
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 agent restart with an unreadable backup state (W5).

package environment

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// B5.6: host.backup-state-unknown is a definitive refusal like host.busy. A timely
// answer fails the run with the code (stored as host.busy, remembered in memory);
// an answer at the deadline stays unconfirmed under the late-proof rule.
func TestRestartUnreadableBackupStateFollowsTheDeadlineRule(t *testing.T) {
	for _, kind := range []string{"timely", "late"} {
		t.Run(kind, func(t *testing.T) {
			f := newRestartFixture(t)
			f.sendStatus, f.sendCode = 409, "host.backup-state-unknown"
			w := f.reserve(t)
			if kind == "late" {
				f.c.service.httpClient.Transport = agentRoundTrip(func(r *http.Request) (*http.Response, error) {
					response, err := f.roundTrip(r)
					if r.URL.Path == "/api/system/agent/restart" {
						f.now = w.row.Deadline
					}
					return response, err
				})
			}
			if !f.step(t, w) {
				require.True(t, f.step(t, w))
			}
			if kind == "timely" {
				assertRestartCode(t, w, "failed", "host.busy")
				require.Equal(t, "host.backup-state-unknown", f.c.code(w.row.RunID, *w.row.Code))
			} else {
				assertRestartCode(t, w, "unknown", "agent.restart-unconfirmed")
				require.Equal(t, "agent.restart-unconfirmed", f.c.code(w.row.RunID, *w.row.Code))
			}
			require.Nil(t, w.row.AcknowledgedAt)
			require.Equal(t, 1, f.calls)
			// A plain host.busy run is never presented as unreadable.
			require.Equal(t, "host.busy", f.c.code("other-run", "host.busy"))
		})
	}
}
