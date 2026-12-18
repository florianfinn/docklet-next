// Source: docklet-next/issues/515
// Revision: 263ab148856805f0a5d2923d66b075db0e11fce3
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 helper, admission and remote layout refusal integration tests.

package upgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	dockerInternal "github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	core "github.com/florianfinn/docklet-next/backend/internal/selfupdate"
	"github.com/florianfinn/docklet-next/backend/internal/version"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	"github.com/florianfinn/docklet-next/types/base"
	dto "github.com/florianfinn/docklet-next/types/system"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func runLiteralImageHelper(t *testing.T, data string, op core.Operation) {
	t.Helper()
	root := t.TempDir()
	service, variable := "hub", "HUB_IMAGE"
	if op.Role == "agent" {
		service, variable = "agent", "DOCKLET_AGENT_IMAGE"
	}
	current := repository(op.Role) + ":1.0.0"
	env, compose := filepath.Join(root, ".env"), filepath.Join(root, "compose.yaml")
	original := []byte(variable + "=" + current + "\n")
	require.NoError(t, os.WriteFile(env, original, 0640))
	composeBytes := []byte(fmt.Sprintf("services:\n  %s:\n    image: %s\n", service, current))
	require.NoError(t, os.WriteFile(compose, composeBytes, 0640))
	replay := core.Replay{Project: "example", Service: service, WorkingDir: root, ConfigFiles: []string{compose}, EnvFile: env, Variable: variable, CurrentReference: current}
	request := core.Request{OpID: op.OpID, Role: op.Role, OldContainerID: op.OldContainerID, Replay: replay, TargetReference: op.TargetRef, TargetVersion: op.TargetVersion, Deadline: op.Deadline, AppUID: os.Geteuid(), AppGID: os.Getegid()}
	path := core.RequestPath(data, op.OpID)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0750))
	require.NoError(t, core.WriteJSON(path, request))
	// Missing execution hooks also ensure the helper never reaches replacement.
	err := (core.Helper{}).Run(t.Context(), data, op.OpID)
	require.True(t, core.HasCode(err, core.CodeLayout), "%v", err)
	contents, err := os.ReadFile(env)
	require.NoError(t, err)
	require.Equal(t, original, contents)
	contents, err = os.ReadFile(compose)
	require.NoError(t, err)
	require.Equal(t, composeBytes, contents)
	require.NoFileExists(t, env+".docklet-previous."+op.OpID)
}

func TestHelperLayoutRefusalSettlesRunAPI(t *testing.T) {
	db := updateDB(t)
	s := NewService(db, nil, nil, &config.Config{})
	s.data = t.TempDir()
	op := core.Operation{OpID: "literal-image", Role: "hub", EnvironmentID: "0", OldContainerID: "current", TargetRef: repository("hub") + ":1.0.1@sha256:" + testDigest, TargetVersion: "1.0.1", Deadline: time.Now().Add(core.OperationTimeout)}
	op, created, err := s.reserveRun(t.Context(), s.store, op, "operator", "operator", nil)
	require.NoError(t, err)
	require.True(t, created)

	runLiteralImageHelper(t, s.data, op)
	observer := s.observer()
	observer.Cleanup = nil
	done, err := observer.Advance(t.Context())
	require.NoError(t, err)
	require.True(t, done)

	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("Activity", "1.0.0"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithContext(ctx, context.WithValue(ctx.Context(), middleware.ContextKeyUserPermissions, authz.SudoPermissionSet())))
	})
	activity.RegisterActivities(api, activity.NewHandler(activity.NewActivityService(db, nil), activity.EnvironmentDependencies{}))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/environments/0/activities/"+op.RunID, nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var reply base.ApiResponse[activityDTO.Detail]
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &reply))
	require.Equal(t, activityDTO.StatusFailed, reply.Data.Activity.Status)
	require.Equal(t, string(activityDTO.CodeSelfUpdateLayout), reply.Data.Activity.MessageCode)
	settled, err := s.store.Read(t.Context())
	require.NoError(t, err)
	require.Equal(t, "failed-pre-effect", settled.Outcome)
	require.Equal(t, core.CodeLayout, settled.Code)
}

func TestHubLayoutRefusalIsBoundToContainerForCheckAndStart(t *testing.T) {
	updateStamp(t)
	s := newLayoutHub(t)
	id := "current"
	s.selfID = func() (string, error) { return id, nil }

	before, err := s.Check(t.Context(), "0")
	require.NoError(t, err)
	require.Equal(t, "available", before.Eligibility.State)

	rememberLayoutRefusal(t, s, id)
	refused, err := s.Check(t.Context(), "0")
	require.NoError(t, err)
	require.Equal(t, "not-eligible", refused.Eligibility.State)
	require.Equal(t, core.CodeLayout, refused.Eligibility.Code)
	input := dto.SelfUpdateEnvelope{TargetVersion: "1.0.1"}
	_, err = s.StartUpdate(t.Context(), "0", input, "operator", "operator")
	require.True(t, core.HasCode(err, core.CodeLayout), "%v", err)

	// A new process and container still see the previous operation, but the
	// previous installation's refusal does not block the new one.
	s.store = core.NewStore(s.db)
	id = "recreated"
	eligible, err := s.Check(t.Context(), "0")
	require.NoError(t, err)
	require.Equal(t, "available", eligible.Eligibility.State)
	require.Equal(t, core.CodeLayout, eligible.Operation.Code)
	started, err := s.StartUpdate(t.Context(), "0", input, "operator", "operator")
	require.NoError(t, err)
	require.True(t, started.Accepted)
}

func TestHubLayoutRefusalSettledDuringResolutionBlocksReservation(t *testing.T) {
	updateStamp(t)
	s := newLayoutHub(t)
	resolve := s.resolve
	s.resolve = func(ctx context.Context, repo, target string, transport http.RoundTripper) (string, error) {
		rememberLayoutRefusal(t, s, "current")
		return resolve(ctx, repo, target, transport)
	}

	_, err := s.StartUpdate(t.Context(), "0", dto.SelfUpdateEnvelope{TargetVersion: "1.0.1"}, "operator", "operator")
	require.True(t, core.HasCode(err, core.CodeLayout), "%v", err)
	settled, err := s.store.Read(t.Context())
	require.NoError(t, err)
	require.Equal(t, "prior-refusal", settled.OpID)
}

func newLayoutHub(t *testing.T) *Service {
	t.Helper()
	db := updateDB(t)
	data := t.TempDir()
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1.56")
		w.Header().Set("Content-Type", "application/json")
		switch path {
		case "/_ping":
			w.Header().Set("Api-Version", "1.56")
			_, _ = w.Write([]byte("OK"))
		case "/containers/current/json", "/containers/recreated/json":
			id := strings.Split(path, "/")[2]
			labels := map[string]string{api.ProjectLabel: "example", api.ServiceLabel: "hub", api.WorkingDirLabel: "/opt/example", api.ConfigFilesLabel: "/opt/example/compose.yaml"}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id": id, "Config": map[string]any{"Image": repository("hub") + ":1.0.0", "Labels": labels},
				"Mounts": []any{
					map[string]any{"Type": "bind", "Source": "/host/docker.sock", "Destination": "/var/run/docker.sock", "RW": true},
					map[string]any{"Type": "bind", "Source": "/host/data", "Destination": data, "RW": true},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(engine.Close)
	cli, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(engine.URL, "http://")), client.WithAPIVersion("1.56"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	docker := dockerInternal.NewDockerClientService(t.Context(), db, nil, nil).WithClient(cli)
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name":"v1.0.1","published_at":"2026-11-01T12:00:00Z"}]`))
	}))
	t.Cleanup(feed.Close)
	s := NewService(db, docker, version.NewVersionService(feed.Client(), false, feed.URL, "1.0.0", "example", nil, nil), &config.Config{})
	s.data = data
	s.selfID = func() (string, error) { return "current", nil }
	s.runningVersion = func() string { return "1.0.0" }
	s.resolve = func(_ context.Context, repo, v string, _ http.RoundTripper) (string, error) {
		return repo + ":" + v + "@sha256:" + testDigest, nil
	}
	return s
}

func rememberLayoutRefusal(t *testing.T, s *Service, containerID string) {
	t.Helper()
	op := core.Operation{OpID: "prior-refusal", Role: "hub", EnvironmentID: "0", OldContainerID: containerID, TargetRef: repository("hub") + ":1.0.1@sha256:" + testDigest, TargetVersion: "1.0.1", Deadline: time.Now().Add(core.OperationTimeout)}
	_, created, err := s.store.Reserve(t.Context(), op, nil)
	require.NoError(t, err)
	require.True(t, created)
	changed, err := s.store.Change(t.Context(), op.OpID, func(_ *gorm.DB, op *core.Operation) error {
		op.Phase, op.Outcome, op.Code = "settled", "failed-pre-effect", core.CodeLayout
		return nil
	})
	require.NoError(t, err)
	require.True(t, changed)
}

func TestRemoteLayoutRefusalReachesFleetTargetAndActivity(t *testing.T) {
	updateStamp(t)
	for _, edge := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "edge"}[edge], func(t *testing.T) {
			f := newUpdateTransport(t, edge)
			configureUpdateFeed(t, f)
			f.currentContract.Store(true)
			f.hub.Stop()
			hub := restartHub(t, f, true)
			_, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
			require.NoError(t, err)
			select {
			case <-f.daemon.created:
			case <-time.After(10 * time.Second):
				t.Fatal("agent helper was not started")
			}
			hub.Stop()
			f.agent.Stop()
			op, err := f.agent.store.Read(t.Context())
			require.NoError(t, err)
			require.NotNil(t, op)
			runLiteralImageHelper(t, f.agent.data, *op)
			done, err := f.agent.observer().Advance(t.Context())
			require.NoError(t, err)
			require.True(t, done)

			hub = restartHub(t, f, true)
			require.Eventually(t, func() bool { return readPlan(t, hub).Phase == "settled" }, 10*time.Second, 50*time.Millisecond)
			hub.Stop()
			projected, err := hub.FleetStatus(t.Context())
			require.NoError(t, err)
			require.Len(t, projected.Agents, 1)
			target := projected.Agents[0]
			require.Equal(t, "failed-pre-effect", target.Outcome)
			require.Equal(t, core.CodeLayout, target.Code)
			var run activity.Activity
			require.NoError(t, f.db.First(&run, "id=?", target.RunID).Error)
			require.Equal(t, activityDTO.StatusFailed, run.Status)
			require.Equal(t, core.CodeLayout, run.MessageCode)
		})
	}
}
