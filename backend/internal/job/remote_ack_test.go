// Source: docklet-next/docs/design/run-gate.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original settlement of a confirmed remote run that the agent has already forgotten.

package job

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/internal/job/children/remote"
	"github.com/florianfinn/docklet-next/types/contract"
	"github.com/florianfinn/docklet-next/types/scheduler"
	"github.com/florianfinn/docklet-next/types/version"
)

// The hub confirmed the result, the acknowledgement's answer was lost, and the agent dropped the run meanwhile.
func TestForgottenConfirmedRemoteRunSettles(t *testing.T) {
	db := setupSettingsTestDBInternal(t)
	require.NoError(t, db.AutoMigrate(&environment.Environment{}))
	q := newJobCoordinatorForTestInternal(t, db)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/app-version":
			_ = json.MarshalWrite(w, version.Info{AgentContractVersion: contract.AgentHubVersion, AgentContractFingerprint: contract.AgentHubFingerprint})
		case strings.HasSuffix(r.URL.Path, "/system/health"):
		default:
			http.Error(w, "job run not found", http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	require.NoError(t, db.Create(&environment.Environment{ID: "remote", Name: "agent", ApiUrl: server.URL, AccessToken: new("example"), Enabled: true}).Error)
	run, err := q.Submit(t.Context(), scheduler.Request{JobID: "scheduled-prune", EnvironmentID: "remote", Trigger: "manual"})
	require.NoError(t, err)
	require.NoError(t, q.UpdateRun(t.Context(), run, func(current *scheduler.Run) error {
		current.RemoteAccepted, current.RemoteDeliveryAttempted = true, true
		current.RemoteOutcome = &scheduler.Outcome{Status: scheduler.Succeeded, Message: "pruned"}
		run = *current
		return nil
	}))

	outcome, err := remote.New(q, nil, environment.NewEnvironmentService(db, server.Client(), nil, nil, nil, nil)).Deliver(t.Context(), run)
	require.NoError(t, err)
	require.Equal(t, scheduler.Succeeded, outcome.Status)
	stored, err := q.Get(t.Context(), "remote", run.JobID, run.ID)
	require.NoError(t, err)
	require.True(t, stored.RemoteSettled)
}
