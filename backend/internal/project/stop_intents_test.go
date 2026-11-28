// Source: docklet-next/issues/335
// Revision: 14e11ba9c022d57c29bd36c8ed24780763327d0c
// Retrieved: 2026-11-03
// License: Apache-2.0
// Deviations: Original success-only Compose stop/down intent producer assertions; already exited members are acknowledged as stopped.

package project

import (
	"context"
	"encoding/json"
	"errors"
	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/runtimeintent"
	userDTO "github.com/florianfinn/docklet-next/types/user"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHB5ProjectStopAndDownPersistAllMembers(t *testing.T) {
	for _, operation := range []string{"stop", "down"} {
		for _, fail := range []bool{false, true} {
			t.Run(operation+map[bool]string{false: "-success", true: "-failed"}[fail], func(t *testing.T) {
				svc, root := runtimeIdentityFixture(t)
				row := runtimeIdentityProject(t, svc, root, "example-project", "example", "services:\n  app:\n    image: registry.example.com/app:1\n")
				daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if strings.HasSuffix(r.URL.Path, "/containers/json") {
						// Docker lists exited members only for all=1.
						require.Equal(t, "1", r.URL.Query().Get("all"))
						app := map[string]string{"com.docker.compose.service": "app", "com.docker.compose.config-hash": "example", "com.docker.compose.oneoff": "False"}
						job := map[string]string{"com.docker.compose.service": "app", "com.docker.compose.config-hash": "example", "com.docker.compose.oneoff": "True"}
						hook := map[string]string{"com.docker.compose.service": "app", "com.docker.compose.oneoff": "False"}
						gone := map[string]string{"com.docker.compose.service": "gone", "com.docker.compose.config-hash": "example", "com.docker.compose.oneoff": "False"}
						member := func(id, state string, labels map[string]string) map[string]any {
							return map[string]any{"Id": id, "Names": []string{"/example-" + id}, "State": state, "Labels": labels}
						}
						// Active containers count only when Compose stop acts on them; every exited
						// container of the project is acknowledged, including jobs, hooks and orphans.
						_ = json.NewEncoder(w).Encode([]any{member("running", "running", app), member("looping", "restarting", app), member("held", "paused", app), member("stopped", "exited", app),
							member("job-exited", "exited", job), member("hook-exited", "exited", hook), member("orphan-exited", "exited", gone),
							member("job-running", "running", job), member("hook-running", "running", hook), member("orphan-running", "running", gone)})
						return
					}
					w.WriteHeader(200)
				}))
				defer daemon.Close()
				svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, daemon)}
				svc.initChildren(nil, nil)
				previousStop, previousDown := composeStopProjectServices, composeDownProject
				defer func() { composeStopProjectServices, composeDownProject = previousStop, previousDown }()
				var stopping time.Time
				effect := func() error {
					stopping = time.Now().UTC()
					time.Sleep(5 * time.Millisecond)
					if fail {
						return errors.New("synthetic stop failure")
					}
					return nil
				}
				composeStopProjectServices = func(context.Context, *compose.Project, []string) error { return effect() }
				composeDownProject = func(context.Context, *compose.Project, bool) error { return effect() }
				var err error
				if operation == "stop" {
					err = svc.StopProject(t.Context(), row.ID, userDTO.SystemUser)
				} else {
					err = svc.DownProject(t.Context(), row.ID, userDTO.SystemUser)
				}
				var rows []runtimeintent.Row
				require.NoError(t, svc.db.Find(&rows).Error)
				if fail {
					require.Error(t, err)
					require.Empty(t, rows)
				} else {
					require.NoError(t, err)
					ids := []string{}
					for _, r := range rows {
						ids = append(ids, r.ContainerID)
					}
					require.ElementsMatch(t, []string{"running", "looping", "held", "stopped", "job-exited", "hook-exited", "orphan-exited"}, ids)
					require.Equal(t, row.ID, rows[0].ProjectID)
					// Intents carry the time before the stop, so a start during the stop ends them.
					for _, r := range rows {
						require.True(t, r.RecordedAt.Before(stopping), r.RecordedAt)
					}
				}
			})
		}
	}
}

func TestHB5ContainerIntentAfterCancellationAndWithoutProject(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	row := runtimeIdentityProject(t, svc, root, "example-project", "example", "services:\n  app:\n    image: registry.example.com/app:1\n")
	require.NoError(t, svc.db.Model(&Project{}).Where("id=?", row.ID).Update("compose_project_name", "").Error)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, svc.RecordContainerStopIntent(ctx, "managed", "/example-app", "example", time.Now().UTC()))
	require.NoError(t, svc.RecordContainerStopIntent(t.Context(), "unmanaged", "/standalone", "", time.Now().UTC()))
	var rows []runtimeintent.Row
	require.NoError(t, svc.db.Order("container_id").Find(&rows).Error)
	require.Len(t, rows, 2)
	require.Equal(t, row.ID, rows[0].ProjectID)
	require.Empty(t, rows[1].ProjectID)
}
