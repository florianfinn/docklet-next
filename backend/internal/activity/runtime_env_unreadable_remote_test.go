// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 public-data check for a down against an unreadable .env over Direct and Edge. BE2.3: the admission refusal names the unreadable .env for hubs at contract 35.

package activity_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	"github.com/stretchr/testify/require"
)

// BE2.2 (down): admission refuses the down before any run exists; neither the
// refusal nor any stored activity names the host path.
func TestRuntimeDownEnvUnreadableDirectEdge(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	for _, isEdge := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge], func(t *testing.T) {
			f := newRemoteIntegration(t, isEdge)
			target := activity.RuntimeTarget{Kind: "stack", ID: "example-project"}
			path := f.agent.project(target.ID, target.ID, "name: example_stack\nservices:\n  app:\n    image: registry.example.com/app:1\n")
			envPath := filepath.Join(path, ".env")
			require.NoError(t, os.WriteFile(envPath, []byte("SYNTHETIC=1\n"), 0))
			t.Cleanup(func() { _ = os.Chmod(envPath, 0o600) })
			command := f.command(activity.RuntimeDownProject, target)
			_, err := f.hub.Admit(t.Context(), command)
			var refusal *activity.RuntimeTargetError
			require.True(t, errors.As(err, &refusal), "refused at admission: %v", err)
			require.Equal(t, "runtime.target-unavailable", refusal.Code)
			require.NotContains(t, err.Error(), path)
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem, "BE2.3: the refusal names the unreadable .env")
			require.Equal(t, &imageDTO.RuntimeEnvUnreadable{Code: "project.env-unreadable", File: ".env", UID: os.Geteuid(), GID: os.Getegid()}, problem.Problem.EnvUnreadable)
			require.Zero(t, f.executeCalls.Load(), "no run reaches the agent")
			var runs []activity.Activity
			require.NoError(t, f.db.Find(&runs).Error)
			var messages []activity.ActivityMessage
			require.NoError(t, f.db.Find(&messages).Error)
			stored, err := json.Marshal([]any{runs, messages})
			require.NoError(t, err)
			require.NotContains(t, string(stored), path, "no stored activity names the host path")
		})
	}
}

// BE2.3 (parity): the agent's admission-time resolve names the unreadable .env over
// Direct and Edge for a contract 35 hub; a hub below 35 keeps today's unavailable answer.
func TestRuntimeEnvUnreadableResolveDirectEdge(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	for _, isEdge := range []bool{false, true} {
		for _, header := range []string{"", "34"} {
			t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge]+map[string]string{"": "", "34": "/hub34"}[header], func(t *testing.T) {
				f := newRemoteIntegration(t, isEdge)
				target := activity.RuntimeTarget{Kind: "stack", ID: "example-project"}
				path := f.agent.project(target.ID, target.ID, "name: example_stack\nservices:\n  app:\n    image: registry.example.com/app:1\n")
				envPath := filepath.Join(path, ".env")
				require.NoError(t, os.WriteFile(envPath, []byte("SYNTHETIC=1\n"), 0))
				t.Cleanup(func() { _ = os.Chmod(envPath, 0o600) })
				if header != "" {
					f.handlerMu.Lock()
					inner := f.receiverHandler
					f.receiverHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						r.Header.Set(activitytypes.RuntimeHubContractHeader, header)
						inner.ServeHTTP(w, r)
					})
					f.handlerMu.Unlock()
				}
				_, err := f.sender.Resolve(t.Context(), activitytypes.RuntimeTargetRequest{Registration: activitytypes.RuntimeExecutorIdentity{ManagerID: f.store.ManagerID, RegistrationID: f.store.RegistrationID, ExecutorGeneration: f.store.ExecutorGeneration}, Target: target})
				require.Error(t, err)
				require.NotContains(t, err.Error(), path)
				if header == "34" {
					require.ErrorIs(t, err, activity.ErrRuntimeTransport, "a hub below 35 keeps the unavailable answer")
					return
				}
				var problem *imageDTO.OperationError
				require.ErrorAs(t, err, &problem)
				require.Equal(t, "runtime.target-unavailable", problem.Problem.Code)
				require.Equal(t, &imageDTO.RuntimeEnvUnreadable{Code: "project.env-unreadable", File: ".env", UID: os.Geteuid(), GID: os.Getegid()}, problem.Problem.EnvUnreadable)
				encoded, err := json.Marshal(problem)
				require.NoError(t, err)
				require.NotContains(t, string(encoded), path)
			})
		}
	}
}
