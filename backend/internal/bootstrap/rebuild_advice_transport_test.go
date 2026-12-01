// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original rebuild advice parity through real agent inventory handlers over Direct and Edge.

package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/auth"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/container"
	"github.com/florianfinn/docklet-next/backend/internal/container/children/origin"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/cookie"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
	authDTO "github.com/florianfinn/docklet-next/types/auth"
	userDTO "github.com/florianfinn/docklet-next/types/user"
	"github.com/labstack/echo/v5"
	dockercontainer "github.com/moby/moby/api/types/container"
	dockerimage "github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

const (
	adviceOldImageID = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	adviceNewImageID = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// mountAdviceAgentInternal serves the agent's real container and image routes.
// c-old runs the scanned image while the tag moves to the unscanned image.
func mountAdviceAgentInternal(t *testing.T, x *m15Transport) {
	t.Helper()
	db := m27DB(t)
	settingsService := m27Settings(t, db)
	const ref = "demo-app:latest"
	containers := []dockercontainer.Summary{
		{ID: "c-old", Names: []string{"/old"}, Image: ref, ImageID: adviceOldImageID, State: "running"},
		{ID: "c-new", Names: []string{"/new"}, Image: ref, ImageID: adviceNewImageID, State: "running"},
	}
	images := []dockerimage.Summary{{ID: adviceNewImageID, RepoTags: []string{ref}, Created: 1764000000}, {ID: adviceOldImageID, Created: 1763000000}}
	var moved atomic.Bool
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/containers/json"):
			rows := append([]dockercontainer.Summary(nil), containers[0])
			if moved.Load() {
				rows[0].Image = rows[0].ImageID
				rows = append(rows, containers[1])
			}
			_ = json.NewEncoder(w).Encode(rows)
		case strings.HasSuffix(path, "/images/json"):
			_ = json.NewEncoder(w).Encode(images)
		case strings.Contains(path, "/images/") && strings.HasSuffix(path, "/json"):
			id := adviceOldImageID
			if moved.Load() {
				if strings.HasSuffix(path, "/"+adviceOldImageID+"/json") {
					http.NotFound(w, r)
					return
				}
				id = adviceNewImageID
			}
			_ = json.NewEncoder(w).Encode(dockerimage.InspectResponse{ID: id, Created: "2026-11-13T00:00:00Z"})
		case strings.Contains(path, "/containers/") && strings.HasSuffix(path, "/json"):
			id := strings.TrimSuffix(path[strings.LastIndex(path, "/containers/")+len("/containers/"):], "/json")
			for _, c := range containers {
				if c.ID == id {
					_ = json.NewEncoder(w).Encode(dockercontainer.InspectResponse{ID: c.ID, Name: c.Names[0], Image: c.ImageID, Config: &dockercontainer.Config{Image: c.Image, Labels: c.Labels}, State: &dockercontainer.State{Status: c.State}})
					return
				}
			}
			http.NotFound(w, r)
		case strings.HasSuffix(path, "/networks"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(path, "/volumes"):
			_, _ = w.Write([]byte(`{"Volumes":[],"Warnings":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { daemon.CloseClientConnections(); daemon.Close() })
	cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.41"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	dockerService := docker.NewDockerClientService(t.Context(), nil, nil, nil).WithClient(cli)
	checks := imageupdate.NewImageUpdateService(db, settingsService, nil, dockerService, nil, nil, nil)
	observed, err := checks.ReadLocalUpdateInfo(t.Context(), ref)
	require.NoError(t, err)
	require.Equal(t, "local", observed.State)
	moved.Store(true)
	evidence := func(context.Context, []string) (map[string]query.RebuildEvidence, error) {
		return map[string]query.RebuildEvidence{adviceOldImageID: {Count: 2, HighestSeverity: "CRITICAL", CompletedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}}, nil
	}
	imageService := image.NewImageService(db, dockerService, nil, nil, nil, nil, nil, nil).WithRebuildAdviceReaders(evidence, nil)
	containerService := container.NewContainerService(nil, dockerService, imageService, settingsService, nil)

	agent := echo.New()
	agentConfig := huma.DefaultConfig("advice agent", "test")
	agentConfig.Security = handlerutil.DefaultOperationSecurity()
	// Container and image DTOs share short names; the production namer separates them by package.
	agentConfig.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", func(t reflect.Type, hint string) string {
		return path.Base(t.PkgPath()) + huma.DefaultSchemaNamer(t, hint)
	})
	api := humaecho.NewWithGroup(agent, agent.Group("/api"), agentConfig)
	cfg := &config.Config{AgentMode: true, AgentToken: "example"}
	api.UseMiddleware(auth.NewHumaMiddleware(api, &auth.AuthService{}, nil, nil, nil, cfg))
	api.UseMiddleware(middleware.AccessMiddleware(api))
	appCtx := handlerutil.NewActivityAppContext(t.Context())
	container.RegisterContainers(api, containerService, dockerService, settingsService, nil, appCtx)
	image.RegisterImages(api, dockerService, imageService, nil, settingsService, nil, nil, appCtx)
	var handler http.Handler = agent
	x.inventory.Store(&handler)
	overlay := (&origin.Store{DB: x.fixture.db.DB, LocalRegistration: "hub"}).Overlay
	x.overlay.Store(&overlay)
}

type adviceRow struct {
	ID         string `json:"id"`
	Image      string `json:"image"`
	UpdateInfo *struct {
		ImageRef      string          `json:"imageRef"`
		State         string          `json:"state"`
		RebuildAdvice json.RawMessage `json:"rebuildAdvice"`
	} `json:"updateInfo"`
}

// hasAdviceInternal is true only for the exact advice the fixtures produce: the real
// agent producer for sha256:old and the project wire DTO for sha256:advised.
func hasAdviceInternal(raw json.RawMessage) bool {
	var advice struct {
		ImageID         string `json:"imageId"`
		FindingCount    int    `json:"findingCount"`
		HighestSeverity string `json:"highestSeverity"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &advice) != nil {
		return false
	}
	expected := map[string]int{adviceOldImageID: 2, "sha256:advised": 3}
	count, known := expected[advice.ImageID]
	return known && advice.FindingCount == count && advice.HighestSeverity == "CRITICAL"
}

func advisedRowsInternal(t *testing.T, body string) map[string]bool {
	t.Helper()
	var list struct {
		Data []adviceRow `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &list), body)
	out := map[string]bool{}
	for _, row := range list.Data {
		out[row.ID] = row.UpdateInfo != nil && hasAdviceInternal(row.UpdateInfo.RebuildAdvice)
	}
	return out
}

func TestRebuildAdviceRealAgentInventoryDirectAndEdge(t *testing.T) {
	for _, mode := range []string{"direct", "edge"} {
		t.Run(mode, func(t *testing.T) {
			x := newM15Transport(t, mode)
			mountAdviceAgentInternal(t, x)
			read := func(path string) string {
				r := httptest.NewRequest("GET", "/api/environments/example/"+path, nil)
				r.AddCookie(&http.Cookie{Name: cookie.InsecureTokenCookieName, Value: x.fixture.tokens.BrowserToken})
				w := httptest.NewRecorder()
				x.hub.ServeHTTP(w, r)
				require.Equal(t, 200, w.Code, path+": "+w.Body.String())
				return w.Body.String()
			}
			check := func(phase string) {
				body := read("containers?limit=20")
				require.Equal(t, map[string]bool{"c-old": true, "c-new": false}, advisedRowsInternal(t, body), phase+": container list through the origin overlay")
				var list struct {
					Data []adviceRow `json:"data"`
				}
				require.NoError(t, json.Unmarshal([]byte(body), &list))
				for _, row := range list.Data {
					if row.ID == "c-old" {
						require.Equal(t, adviceOldImageID, row.Image)
						require.Equal(t, row.Image, row.UpdateInfo.ImageRef, phase+": list reference matches the observation")
					}
				}
				var detail struct {
					Data adviceRow `json:"data"`
				}
				require.NoError(t, json.Unmarshal([]byte(read("containers/c-old")), &detail))
				require.True(t, hasAdviceInternal(detail.Data.UpdateInfo.RebuildAdvice), phase+": container details")
				require.Equal(t, map[string]bool{adviceOldImageID: true, adviceNewImageID: false}, advisedRowsInternal(t, read("images?limit=20")), phase+": image list")
			}
			check("live")
			// The agent becomes unavailable; the hub replays its last bodies.
			var down http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(503)
				_, _ = w.Write([]byte(`{"success":false,"code":"agent.unavailable"}`))
			})
			x.inventory.Store(&down)
			check("replay")
		})
	}
}

func projectAdviceInternal(t *testing.T, body string) map[string]bool {
	t.Helper()
	var list struct {
		Data []struct {
			ID         string `json:"id"`
			UpdateInfo *struct {
				ServiceUpdates map[string]struct {
					UpdateInfo *struct {
						RebuildAdvice json.RawMessage `json:"rebuildAdvice"`
					} `json:"updateInfo"`
				} `json:"serviceUpdates"`
			} `json:"updateInfo"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &list), body)
	out := map[string]bool{}
	for _, row := range list.Data {
		advised := false
		if row.UpdateInfo != nil {
			for _, service := range row.UpdateInfo.ServiceUpdates {
				advised = advised || (service.UpdateInfo != nil && hasAdviceInternal(service.UpdateInfo.RebuildAdvice))
			}
		}
		out[row.ID] = advised
	}
	return out
}

// The project list carries managed and runtime-only rows with advice live and on
// replay; the assigned list strips advice live and fails closed while the agent is
// away, because it has no snapshot to serve.
func TestRebuildAdviceProjectListReplayDirectAndEdge(t *testing.T) {
	for _, mode := range []string{"direct", "edge"} {
		t.Run(mode, func(t *testing.T) {
			x := newM15Transport(t, mode)
			x.discovered.Store(true)
			f := x.fixture
			u, err := f.users.CreateUser(t.Context(), &user.User{Username: "viewer"})
			require.NoError(t, err)
			require.NoError(t, f.users.SetAppAssignments(t.Context(), u.ID, []userDTO.AppAssignment{{EnvironmentID: "example", ProjectID: "project-uuid", Level: "restricted"}}))
			tokens, err := f.svc.CompleteLogin(t.Context(), u, authDTO.SessionMeta{}, "local")
			require.NoError(t, err)
			list := func(browserToken string) *httptest.ResponseRecorder {
				r := httptest.NewRequest("GET", "/api/environments/example/projects?limit=5", nil)
				r.AddCookie(&http.Cookie{Name: cookie.InsecureTokenCookieName, Value: browserToken})
				w := httptest.NewRecorder()
				x.hub.ServeHTTP(w, r)
				return w
			}
			admin := list(f.tokens.BrowserToken)
			require.Equal(t, 200, admin.Code)
			require.Equal(t, map[string]bool{"foreign": false, "project-uuid": true, "compose:runtime-only": true}, projectAdviceInternal(t, admin.Body.String()), "live: managed and runtime-only rows")
			assigned := list(tokens.BrowserToken)
			require.Equal(t, 200, assigned.Code)
			require.Equal(t, map[string]bool{"project-uuid": false}, projectAdviceInternal(t, assigned.Body.String()), "live: the assigned list strips advice")

			x.listFailure.Store(true)
			replay := list(f.tokens.BrowserToken)
			require.Equal(t, 200, replay.Code, replay.Body.String())
			require.Equal(t, map[string]bool{"foreign": false, "project-uuid": true, "compose:runtime-only": true}, projectAdviceInternal(t, replay.Body.String()), "replay keeps the advice of both row kinds")
			closed := list(tokens.BrowserToken)
			require.Equal(t, 503, closed.Code)
			require.Contains(t, closed.Body.String(), `"code":"access.unavailable"`)
			require.NotContains(t, closed.Body.String(), "rebuildAdvice", "the assigned list never falls back to a stored body")
		})
	}
}
