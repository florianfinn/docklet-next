// Source: docklet-next/issues/834
// Revision: 6e1e794b11ec0da23fe90c81cc68528b085ef980
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original loaded-input baseline exemption admission regressions.

package project

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

// The daemon response follows Docker's All filter and supplies Config.Image via
// inspect when the summary is ID-like, including containers left only Created.
func driftInputDaemon(t *testing.T, f *lifecycleFixture, directory string, created bool) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := httptest.NewRecorder()
		f.serve(recorder, r)
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &rows))
			for _, row := range rows {
				row["Labels"].(map[string]any)["com.docker.compose.project.working_dir"] = directory
				if created {
					row["State"] = "created"
				}
			}
			if created && r.URL.Query().Get("all") != "1" && r.URL.Query().Get("all") != "true" {
				rows = nil
			}
			w.Header().Set("Content-Type", "application/json")
			require.NoError(t, json.NewEncoder(w).Encode(rows))
			return
		}
		for key, values := range recorder.Header() {
			w.Header()[key] = values
		}
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(recorder.Body.Bytes())
	}))
	t.Cleanup(server.Close)
	cli, err := client.New(client.WithHost(server.URL), client.WithAPIVersion("1.48"), client.WithHTTPClient(server.Client()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	f.daemon.Client = cli
}

func driftInputFixture(t *testing.T, nested, created bool, expression, env string) *lifecycleFixture {
	t.Helper()
	f := newLifecycleFixture(t)
	composePath := filepath.Join(f.project.Path, "compose.yaml")
	prefix := ""
	if nested {
		require.NoError(t, os.Mkdir(filepath.Join(f.project.Path, "repo"), 0700))
		require.NoError(t, os.Remove(composePath))
		composePath = filepath.Join(f.project.Path, "repo", "compose.yaml")
		prefix = "COMPOSE_FILE=repo/compose.yaml\n"
		require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "repo", ".env"), []byte("DIMG=registry.example.com/ignored:2\n"), 0600))
	}
	require.NoError(t, os.WriteFile(composePath, []byte("services:\n  app:\n    image: "+expression+"\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte(prefix+"DIMG=registry.example.com/app:1.0.0\nREPO=registry.example.com/app\nTAG=1.0.0\n"), 0600))
	driftInputDaemon(t, f, filepath.Dir(composePath), false)
	snap := f.establishBaseline()
	require.Equal(t, "registry.example.com/app:1.0.0", snap.Services["app"].Reference)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte(prefix+env), 0600))
	w := f.workloads["app"]
	w.SummaryImage = lifecycleOldID
	w.Running = !created
	f.workloads["app"] = w
	if created {
		driftInputDaemon(t, f, filepath.Dir(composePath), true)
	}
	return f
}

func TestImageDriftLoadedInputAdmission(t *testing.T) {
	cases := []struct {
		name, expression, env string
		created               bool
	}{
		{"removed", "${DIMG:-registry.example.com/fallback:2}", "", false},
		{"empty-default", "${DIMG:-registry.example.com/fallback:2}", "DIMG=\n", false},
		{"created", "${DIMG:-registry.example.com/fallback:2}", "", true},
		{"multi-variable-default", "${REPO:-registry.example.com/fallback}:${TAG:-2}", "REPO=registry.example.com/app\n", false},
		{"partial-tag-default", "registry.example.com/app:${TAG:-2}", "", false},
		{"external-env-file", "${DIMG:-registry.example.com/fallback:2}", "COMPOSE_ENV_FILES=external.env\n", false},
	}
	for _, nested := range []bool{false, true} {
		layout := "flat"
		if nested {
			layout = "nested-root-ignored-sibling"
		}
		for _, tc := range cases {
			for _, entry := range []string{"deploy", "redeploy", "lifecycle-update", "services-update"} {
				t.Run(layout+"/"+tc.name+"/"+entry, func(t *testing.T) {
					f := driftInputFixture(t, nested, tc.created, tc.expression, tc.env)
					if tc.name == "external-env-file" {
						require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "external.env"), []byte("DIMG=registry.example.com/app:2\n"), 0600))
						// The overlay must really supply the value, so this is not the "removed" case in disguise.
						snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
						require.NoError(t, err)
						require.Equal(t, "registry.example.com/app:2", snapshot.Model.Services["app"].Image)
						require.True(t, effectiveInterpolationSource(snapshot, tc.expression, "DIMG").External)
					}
					before := f.workloads["app"]
					envBefore := lifecycleFile(t, f, ".env")
					if entry == "deploy" || entry == "redeploy" {
						op := activity.RuntimeDeployProject
						if entry == "redeploy" {
							op = activity.RuntimeRedeployProject
						}
						result := driftInputDeployHTTP(t, f, op)
						require.Equal(t, activityDTO.StatusFailed, result.Status)
						require.NotNil(t, result.ImageLifecycle)
						require.Equal(t, "compose.image-drift", result.ImageLifecycle.Code)
					} else {
						var err error
						if entry == "lifecycle-update" {
							_, current, e := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
							require.NoError(t, e)
							_, err = f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision, Services: []string{"app"}})
						} else {
							err = f.service.UpdateProjectServices(t.Context(), f.project.ID, []string{"app"}, user.Actor{ID: "operator"}, false)
						}
						var problem *imageDTO.OperationError
						require.ErrorAs(t, err, &problem)
						require.Equal(t, "compose.image-drift", problem.Problem.Code)
						require.Equal(t, 409, problem.Status)
						lifecycleCode(t, err, "compose.image-drift")
					}
					require.Equal(t, before, f.workloads["app"])
					require.Equal(t, envBefore, lifecycleFile(t, f, ".env"))
					require.Zero(t, f.deploys)
					require.Zero(t, f.pulls)
					require.Zero(t, f.tagWrites)
					require.Empty(t, lifecyclePoints(t, f))
					var runs int64
					require.NoError(t, f.db.Model(&life.Run{}).Count(&runs).Error)
					require.Zero(t, runs)
				})
			}
		}
	}
}

func TestImageDriftLoadedInputEdits(t *testing.T) {
	for _, nested := range []bool{false, true} {
		for _, tc := range []struct{ name, expression, env string }{
			{"changed", "${DIMG:-registry.example.com/fallback:2}", "DIMG=registry.example.com/app:2\n"},
			{"multi-variable-changed", "${REPO}:${TAG}", "REPO=registry.example.com/app\nTAG=2\n"},
		} {
			t.Run(tc.name+map[bool]string{true: "/nested", false: "/flat"}[nested], func(t *testing.T) {
				f := driftInputFixture(t, nested, false, tc.expression, tc.env)
				require.Empty(t, readDrift(t, f))
				_, err := f.service.PrepareDeployPoint(t.Context(), f.project.ID, "admitted", f.registration)
				require.NoError(t, err)
			})
		}
	}
}

func driftInputDeployHTTP(t *testing.T, f *lifecycleFixture, op activity.RuntimeOperation) activityDTO.RuntimeSnapshot {
	t.Helper()
	h, err := activity.NewRuntimeHTTPService(f.runtime, activity.RuntimeHTTPPorts{
		ApplicationContext: t.Context(),
		Store:              func(context.Context, string) (activity.RuntimeStoreBinding, error) { return f.binding, nil },
		PrepareTarget: func(_ context.Context, _ string, target activity.RuntimeTarget) (activity.RuntimeResolvedTarget, error) {
			return activity.RuntimeResolvedTarget{Target: target}, nil
		},
	})
	require.NoError(t, err)
	h.SetReady(true)
	router := echo.New()
	api := humaecho.NewWithGroup(router, router.Group("/api"), huma.DefaultConfig("drift inputs", "test"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		ctx = huma.WithValue(ctx, middleware.ContextKeyUserPermissions, authz.SudoPermissionSet())
		ctx = huma.WithValue(ctx, user.CurrentUserContextKey{}, &user.Actor{ID: "operator", Username: "operator"})
		next(ctx)
	})
	activity.RegisterRuntimeLifecycle(api, f.activity, op, huma.Operation{OperationID: string(op), Method: http.MethodPost, Path: "/environments/{id}/projects/{projectId}/deploy"})
	request := httptest.NewRequest(http.MethodPost, "/api/environments/0/projects/"+f.project.ID+"/deploy", strings.NewReader(`{"pullPolicy":"never"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", uuid.NewString())
	request.Header.Set("Prefer", "respond-async")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	var body struct {
		Data struct {
			ActivityID string `json:"activityId"`
		}
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.NotEmpty(t, body.Data.ActivityID, fmt.Sprint(response.Body))
	return f.wait(activity.RuntimeAdmissionResult{ActivityID: body.Data.ActivityID})
}

func TestImageDriftLoadedInputLiteralAndRefusedShapes(t *testing.T) {
	for _, expression := range []string{"registry.example.com/app:2", "registry.example.com/app:v${TAG:-2}", "${REPO:-registry.example.com/app}:${TAG:-2}"} {
		t.Run(expression, func(t *testing.T) {
			f := driftInputFixture(t, false, false, "${DIMG:-registry.example.com/app:2}", "")
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: "+expression+"\n"), 0600))
			_, err := f.service.PrepareDeployPoint(t.Context(), f.project.ID, "shape-check", f.registration)
			if imageUsesInterpolation(expression) {
				lifecycleCode(t, err, "compose.image-drift")
			} else {
				require.NoError(t, err)
				require.Empty(t, readDrift(t, f))
			}
		})
	}
}
