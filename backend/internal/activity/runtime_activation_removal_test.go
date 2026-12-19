// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-20
// License: Apache-2.0
// Deviations: Actual environment handler deletion shares durable runtime exclusion and tombstones; M64 typed refusal lists the running run.

package activity_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRuntimeActivationEnvironmentRemovalIsAtomicAndOffline(t *testing.T) {
	hub, executor := activationApp(t, false, ""), activationApp(t, true, uuid.NewString())
	env := activationRemote(t, hub, executor, "direct")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	executor.services.http.onCall = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/start") {
			once.Do(func() { close(entered) })
			<-release
			w.WriteHeader(204)
			return true
		}
		return false
	}
	path, key := "/api/environments/"+env+"/containers/"+runtimeContainerID+"/start", uuid.NewString()
	status, body := activationCall(t, hub, path, key, "respond-async", nil)
	require.Equal(t, 202, status, string(body))
	run := activationRunID(t, body)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("actual executor never started")
	}
	remove := func() (int, string) {
		request, err := http.NewRequest("DELETE", hub.server.URL+"/api/environments/"+env, nil)
		require.NoError(t, err)
		response, err := hub.server.Client().Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, string(body)
	}
	status, text := remove()
	require.Equal(t, 409, status, text)
	// The global-admin refusal lists the executing run; the reachable executor answers, so it is running.
	var blocked struct {
		Code string `json:"code"`
		Runs []struct {
			RunID      string `json:"runId"`
			State      string `json:"state"`
			Releasable bool   `json:"releasable"`
		} `json:"runs"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &blocked))
	require.Equal(t, "run.busy", blocked.Code)
	require.Len(t, blocked.Runs, 1)
	require.Equal(t, run, blocked.Runs[0].RunID)
	require.Equal(t, "running", blocked.Runs[0].State)
	require.False(t, blocked.Runs[0].Releasable)
	var count int64
	require.NoError(t, hub.services.db.Model(&activity.RuntimeRemovedTarget{}).Count(&count).Error)
	require.Zero(t, count)
	unblock()
	activationJoinRun(t, hub, executor, env, run)
	// The refusal probed the run, so the join's refresh may fall inside the query
	// spacing; the follower settles the hub receipt before the executor goes away.
	ref, found, err := hub.services.runtime.Reference(t.Context(), env, run)
	require.NoError(t, err)
	require.True(t, found)
	require.Eventually(t, func() bool {
		snapshot, err := hub.remote.Snapshot(t.Context(), ref)
		return err == nil && snapshot.Status == activitytypes.StatusSuccess
	}, 15*time.Second, 50*time.Millisecond)
	before := executor.services.http.snapshot()
	executor.server.Close()
	require.NoError(t, hub.services.db.Exec("CREATE TRIGGER fixture_activation_delete BEFORE DELETE ON environments BEGIN SELECT RAISE(ABORT,'synthetic removal refusal'); END").Error)
	status, text = remove()
	require.Equal(t, 500, status, text)
	require.NoError(t, hub.services.db.Model(&activity.RuntimeRemovedTarget{}).Count(&count).Error)
	require.Zero(t, count, "failed row deletion rolls back tombstones")
	_, err = hub.env.GetEnvironmentByID(t.Context(), env)
	require.NoError(t, err)
	require.NoError(t, hub.services.db.Exec("DROP TRIGGER fixture_activation_delete").Error)
	status, text = remove()
	require.Equal(t, 200, status, text)
	_, err = hub.env.GetEnvironmentByID(t.Context(), env)
	require.ErrorIs(t, err, environment.ErrEnvironmentNotFound)
	require.NoError(t, hub.services.db.Model(&activity.RuntimeRemovedTarget{}).Where("registration_id = ?", env).Count(&count).Error)
	require.EqualValues(t, 1, count)
	status, body = activationCall(t, hub, path, key, "respond-async", nil)
	require.Equal(t, 410, status, string(body))
	var refusal struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(body, &refusal))
	require.Equal(t, "runtime.target-removed", refusal.Code)
	status, body = activationCall(t, hub, path, uuid.NewString(), "respond-async", nil)
	require.Equal(t, 410, status, string(body))
	require.NoError(t, json.Unmarshal(body, &refusal))
	require.Equal(t, "runtime.target-removed", refusal.Code)
	require.Equal(t, before, executor.services.http.snapshot(), "offline removal and retry never consult the old executor")
	replacement := activationApp(t, true, uuid.NewString())
	replacementID := activationRemote(t, hub, replacement, "direct", uuid.NewString())
	status, body = activationCall(t, hub, "/api/environments/"+replacementID+"/containers/"+runtimeContainerID+"/start", uuid.NewString(), "respond-async", nil)
	require.Equal(t, 202, status, string(body))
	activationJoinRun(t, hub, replacement, replacementID, activationRunID(t, body))
	require.Len(t, runtimeEffectEvents(replacement.services.http.snapshot()), 1, "a new registration does not inherit the removed registration tombstone")
	require.Equal(t, before, executor.services.http.snapshot())

}
