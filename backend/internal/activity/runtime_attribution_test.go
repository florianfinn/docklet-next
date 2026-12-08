// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original attribution refusal and recorded-file mode regression coverage.

package activity_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRuntimeAttributionRefusalAcrossTransports(t *testing.T) {
	for _, refusal := range []struct {
		code   string
		status int
	}{{"compose.env-attribution-unavailable", 503}, {"compose.image-drift", 409}} {
		for _, transport := range []string{"local", "direct", "edge"} {
			for _, op := range []activity.RuntimeOperation{activity.RuntimeDeployProject, activity.RuntimeRedeployProject} {
				t.Run(refusal.code+"/"+transport+"/"+string(op), func(t *testing.T) {
					hub := activationApp(t, false, "")
					executor, env := hub, "0"
					if transport != "local" {
						executor = activationApp(t, true, uuid.NewString())
						env = activationRemote(t, hub, executor, transport)
					}
					suffix, request := activationOperation(executor.services, op)
					executor.services.http.onCall = func(w http.ResponseWriter, r *http.Request) bool {
						if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/containers/json") && strings.Contains(r.URL.Query().Get("filters"), "com.docker.compose.project.working_dir") {
							w.WriteHeader(500)
							_, _ = w.Write([]byte(`{"message":"raw-docker-sentinel"}`))
							return true
						}
						return false
					}
					if refusal.code == "compose.image-drift" {
						require.NoError(t, os.WriteFile(filepath.Join(executor.services.root, "example-project", "compose.yaml"), []byte("name: example_stack\nservices:\n  app:\n    image: ${EXTERNAL_IMAGE:-registry.example.com/definition:1}\n"), 0600))
						executor.services.http.setComposeContainer(true)
						executor.services.http.onCall = nil
					}
					key := uuid.NewString()
					path := "/api/environments/" + env + suffix
					status, body := activationCall(t, hub, path, key, "respond-async", request)
					require.Equal(t, 202, status, string(body))
					run := activationRunID(t, body)
					ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
					defer cancel()
					ref, found, err := hub.services.runtime.Reference(ctx, env, run)
					require.NoError(t, err)
					require.True(t, found)
					var snapshot activitytypes.RuntimeSnapshot
					if transport == "local" {
						snapshot, err = hub.services.runtime.WaitLocal(ctx, ref)
					} else {
						require.NoError(t, hub.remote.WaitDispatch(ctx, run))
						local, ok, e := executor.services.runtime.Reference(ctx, "0", run)
						require.NoError(t, e)
						require.True(t, ok)
						_, err = executor.services.runtime.WaitLocal(ctx, local)
						require.NoError(t, err)
						detail, e := hub.remote.Refresh(ctx, ref)
						require.NoError(t, e)
						snapshot.Activity = detail.Activity
					}
					require.NoError(t, err)
					require.Equal(t, activitytypes.StatusFailed, snapshot.Status)
					require.NotNil(t, snapshot.ImageLifecycle)
					require.Equal(t, refusal.code, snapshot.ImageLifecycle.Code)
					require.Equal(t, refusal.status, snapshot.ImageLifecycle.HTTPStatus)
					// The refusal precedes the deploy point: no run row, point or point evidence, and a free lease.
					require.Empty(t, snapshot.ImageLifecycle.RestorePointID)
					require.Empty(t, snapshot.ImageLifecycle.PointCode)
					var runs, points int64
					require.NoError(t, executor.services.db.Model(&life.Run{}).Where("id = ?", run).Count(&runs).Error)
					require.Zero(t, runs)
					require.NoError(t, executor.services.db.Model(&life.Point{}).Count(&points).Error)
					require.Zero(t, points)
					release, err := executor.services.images.ImageGuard().Acquire(ctx)
					require.NoError(t, err)
					release()
					durable, err := json.Marshal(snapshot)
					require.NoError(t, err)
					require.NotContains(t, string(durable), "raw-docker-sentinel")
					// A retained legacy waiter decodes the durable terminal evidence.
					status, body = activationCall(t, hub, path, key, "", request)
					require.Equal(t, 200, status, string(body)) // deploy compatibility uses an NDJSON stream
					require.Contains(t, string(body), `"code":"`+refusal.code+`"`)
					require.NotContains(t, string(body), "raw-docker-sentinel")
					require.Empty(t, runtimeEffectEvents(executor.services.http.snapshot()))
				})
			}
		}
	}
}
