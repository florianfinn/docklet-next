// Source: docklet-next/issues/335
// Revision: 14e11ba9c022d57c29bd36c8ed24780763327d0c
// Retrieved: 2026-11-03
// License: Apache-2.0
// Deviations: Original success-only Compose stop/down intent producer assertions; M48 #703 start generations, stopped listing members and working-directory attribution.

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
)

// stopDaemon serves a container list and per-container inspects; a missing
// inspect entry answers 404 like a container removed since the list.
func stopDaemon(t *testing.T, list []map[string]any, inspect map[string]map[string]any) *httptest.Server {
	t.Helper()
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/json") && strings.Contains(r.URL.Path, "/containers/") {
			id := strings.TrimSuffix(r.URL.Path[strings.LastIndex(strings.TrimSuffix(r.URL.Path, "/json"), "/")+1:], "/json")
			state, ok := inspect[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"No such container"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": "/" + id, "State": state, "Config": map[string]any{"Labels": map[string]string{}}})
			return
		}
		w.WriteHeader(200)
	}))
	t.Cleanup(daemon.Close)
	return daemon
}

func composeLabels(project, service, oneoff string, hashed bool, workingDir string) map[string]string {
	labels := map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": service, "com.docker.compose.oneoff": oneoff}
	if hashed {
		labels["com.docker.compose.config-hash"] = "hash"
	}
	if workingDir != "" {
		labels["com.docker.compose.project.working_dir"] = workingDir
	}
	return labels
}

// A4/A5/A6: active members by Compose stop filters in any state, already stopped
// listing members (hooks without a config hash), generation from the inspect
// before the operation, nothing on a failed operation.
func TestHB5ProjectStopAndDownAcknowledgeStartGenerations(t *testing.T) {
	for _, operation := range []string{"stop", "down"} {
		for _, fail := range []bool{false, true} {
			t.Run(operation+map[bool]string{false: "-success", true: "-failed"}[fail], func(t *testing.T) {
				svc, root := runtimeIdentityFixture(t)
				row := runtimeIdentityProject(t, svc, root, "example-project", "example", "services:\n  app:\n    image: registry.example.com/app:1\n")
				list := []map[string]any{
					{"Id": "running", "Names": []string{"/example-app-1"}, "State": "running", "Labels": composeLabels("example", "app", "False", true, "")},
					{"Id": "looping", "Names": []string{"/example-app-2"}, "State": "restarting", "Labels": composeLabels("example", "app", "False", true, "")},
					{"Id": "held", "Names": []string{"/example-app-3"}, "State": "paused", "Labels": composeLabels("example", "app", "False", true, "")},
					{"Id": "crashed", "Names": []string{"/example-app-4"}, "State": "exited", "Labels": composeLabels("example", "app", "False", true, "")},
					{"Id": "hook", "Names": []string{"/example-hook"}, "State": "exited", "Labels": composeLabels("example", "hook", "False", false, "")},
					{"Id": "job", "Names": []string{"/example-run"}, "State": "running", "Labels": composeLabels("example", "app", "True", true, "")},
					{"Id": "unselected", "Names": []string{"/example-extra"}, "State": "running", "Labels": composeLabels("example", "extra", "False", true, "")},
					{"Id": "foreign", "Names": []string{"/other-app"}, "State": "exited", "Labels": composeLabels("other", "app", "False", true, "")},
					{"Id": "vanished", "Names": []string{"/example-app-5"}, "State": "running", "Labels": composeLabels("example", "app", "False", true, "")},
					{"Id": "unhashed", "Names": []string{"/example-app-6"}, "State": "running", "Labels": composeLabels("example", "app", "False", false, "")},
				}
				inspect := map[string]map[string]any{
					"running":    {"Status": "running", "StartedAt": "2026-01-01T00:00:01.000000001Z"},
					"looping":    {"Status": "restarting", "StartedAt": "2026-01-01T00:00:02Z"},
					"held":       {"Status": "paused", "StartedAt": "2026-01-01T00:00:03Z"},
					"crashed":    {"Status": "exited", "StartedAt": "2026-01-01T00:00:04Z"},
					"hook":       {"Status": "exited", "StartedAt": "2026-01-01T00:00:05Z"},
					"job":        {"Status": "running", "StartedAt": "2026-01-01T00:00:06Z"},
					"unselected": {"Status": "running", "StartedAt": "2026-01-01T00:00:07Z"},
					"foreign":    {"Status": "exited", "StartedAt": "2026-01-01T00:00:08Z"},
					"unhashed":   {"Status": "running", "StartedAt": "2026-01-01T00:00:10Z"},
				}
				svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, stopDaemon(t, list, inspect))}
				svc.initChildren(nil, nil)
				previousStop, previousDown := composeStopProjectServices, composeDownProject
				defer func() { composeStopProjectServices, composeDownProject = previousStop, previousDown }()
				effect := func() error {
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
				require.NoError(t, svc.db.Order("container_id").Find(&rows).Error)
				if fail {
					require.Error(t, err)
					require.Empty(t, rows)
					return
				}
				require.NoError(t, err)
				got := map[string]string{}
				for _, r := range rows {
					got[r.ContainerID] = r.StartedAt
					require.Equal(t, row.ID, r.ProjectID)
					require.False(t, r.RecordedAt.IsZero())
				}
				require.Equal(t, map[string]string{
					"crashed": "2026-01-01T00:00:04Z",
					"held":    "2026-01-01T00:00:03Z",
					"hook":    "2026-01-01T00:00:05Z",
					"looping": "2026-01-01T00:00:02Z",
					"running": "2026-01-01T00:00:01.000000001Z",
				}, got)
			})
		}
	}
}

// A5: a stack attributed by working directory acknowledges its stopped members.
func TestHB5ProjectStopAcknowledgesWorkingDirectoryMembers(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	row := runtimeIdentityProject(t, svc, root, "example-project", "example", "services:\n  app:\n    image: registry.example.com/app:1\n")
	list := []map[string]any{
		{"Id": "renamed", "Names": []string{"/renamed-app-1"}, "State": "exited", "Labels": composeLabels("renamed", "app", "False", true, row.Path)},
	}
	inspect := map[string]map[string]any{"renamed": {"Status": "exited", "StartedAt": "2026-01-01T00:00:09Z"}}
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, stopDaemon(t, list, inspect))}
	svc.initChildren(nil, nil)
	previousStop := composeStopProjectServices
	defer func() { composeStopProjectServices = previousStop }()
	composeStopProjectServices = func(context.Context, *compose.Project, []string) error { return nil }
	require.NoError(t, svc.StopProject(t.Context(), row.ID, userDTO.SystemUser))
	var rows []runtimeintent.Row
	require.NoError(t, svc.db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, runtimeintent.Row{ContainerID: "renamed", StartedAt: "2026-01-01T00:00:09Z", ContainerName: "renamed", ProjectID: row.ID, RecordedAt: rows[0].RecordedAt}, rows[0])
}

func TestHB5ContainerIntentAfterCancellationAndWithoutProject(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	row := runtimeIdentityProject(t, svc, root, "example-project", "example", "services:\n  app:\n    image: registry.example.com/app:1\n")
	require.NoError(t, svc.db.Model(&Project{}).Where("id=?", row.ID).Update("compose_project_name", "").Error)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, svc.RecordContainerStopIntent(ctx, "managed", "/example-app", "example", "2026-01-01T00:00:00Z"))
	require.NoError(t, svc.RecordContainerStopIntent(t.Context(), "unmanaged", "/standalone", "", "2026-01-01T00:00:00Z"))
	require.NoError(t, svc.RecordContainerStopIntent(t.Context(), "uninspected", "/standalone", "", ""))
	var rows []runtimeintent.Row
	require.NoError(t, svc.db.Order("container_id").Find(&rows).Error)
	require.Len(t, rows, 2)
	require.Equal(t, row.ID, rows[0].ProjectID)
	require.Empty(t, rows[1].ProjectID)
}

// A1: the generation is read before the Compose call; a start during the
// operation creates a new generation that stays unacknowledged.
func TestHB5ProjectStopKeepsGenerationReadBeforeTheCall(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	row := runtimeIdentityProject(t, svc, root, "example-project", "example", "services:\n  app:\n    image: registry.example.com/app:1\n")
	list := []map[string]any{{"Id": "app", "Names": []string{"/example-app-1"}, "State": "exited", "Labels": composeLabels("example", "app", "False", true, "")}}
	inspect := map[string]map[string]any{"app": {"Status": "exited", "StartedAt": "2026-01-01T00:00:01Z"}}
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, stopDaemon(t, list, inspect))}
	svc.initChildren(nil, nil)
	previousStop := composeStopProjectServices
	defer func() { composeStopProjectServices = previousStop }()
	composeStopProjectServices = func(context.Context, *compose.Project, []string) error {
		inspect["app"] = map[string]any{"Status": "running", "StartedAt": "2026-01-01T00:00:02Z"}
		return nil
	}
	require.NoError(t, svc.StopProject(t.Context(), row.ID, userDTO.SystemUser))
	var rows []runtimeintent.Row
	require.NoError(t, svc.db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, "2026-01-01T00:00:01Z", rows[0].StartedAt)
}
