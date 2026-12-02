// Source: docklet-next/issues/724
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original manual result and instance resolution regressions.

package updater

import (
	"context"
	"encoding/json"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/types/base"
	"github.com/florianfinn/docklet-next/types/contract"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	checkDTO "github.com/florianfinn/docklet-next/types/imageupdate"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	versionDTO "github.com/florianfinn/docklet-next/types/version"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestManualContainerInstanceResolution(t *testing.T) {
	full := strings.Repeat("a", 64)
	other := strings.Repeat("a", 12) + strings.Repeat("b", 52)
	for _, tc := range []struct {
		name, id string
		rows     []updateTarget
		want     string
	}{
		{"full", full, []updateTarget{{Kind: "container", ContainerID: full}, {Kind: "container", ContainerID: other}}, full},
		{"unique", full[:12], []updateTarget{{Kind: "stack", ContainerID: other}, {Kind: "container", ContainerID: full}}, full},
		{"ambiguous", full[:12], []updateTarget{{Kind: "container", ContainerID: full}, {Kind: "container", ContainerID: other}}, ""},
		{"unmatched", strings.Repeat("c", 12), []updateTarget{{Kind: "container", ContainerID: full}}, ""},
		{"short", full[:11], []updateTarget{{Kind: "container", ContainerID: full}}, ""},
		{"nonhex", "zzzzzzzzzzzz", []updateTarget{{Kind: "container", ContainerID: full}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPolicyFixture(t)
			for i := range tc.rows {
				tc.rows[i].ID = "app"
				tc.rows[i].Name = "app"
				tc.rows[i].Eligible = true
			}
			f.p.ports.targets = func(context.Context, string) ([]updateTarget, error) { return tc.rows, nil }
			calls := 0
			f.p.ports.checkContainer = func(_ context.Context, _ string, target updateTarget) (*projectDTO.UpdateInfo, error) {
				calls++
				require.Equal(t, tc.want, target.ContainerID)
				return f.check, nil
			}
			_, err := (&UpdaterHandler{updaterService: f.s}).CheckContainerUpdate(context.WithValue(t.Context(), middleware.ContextKeyUserPermissions, authz.SudoPermissionSet()), &dto.CheckContainerInput{EnvironmentID: "0", ContainerID: tc.id})
			if tc.want == "" {
				require.Error(t, err)
				var problem *imageDTO.OperationError
				require.ErrorAs(t, err, &problem)
				require.Equal(t, 404, problem.Status)
				require.Equal(t, "update.target-not-found", problem.Problem.Code)
				require.Zero(t, calls)
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, calls)
			}
		})
	}
}

func TestManualPlatformMismatchPreservesCandidates(t *testing.T) {
	for _, tc := range []struct {
		name, platform string
		response       checkDTO.Response
		mismatch       bool
		want           string
	}{
		{"mismatch", "linux/arm64", checkDTO.Response{State: "current", Platform: "linux/amd64"}, true, "unknown"},
		{"ordinary-unknown", "linux/amd64", checkDTO.Response{State: "unknown", Platform: "linux/amd64"}, false, ""},
		{"invalid-observed-platform", "linux/arm64", checkDTO.Response{State: "current", Platform: "not-a-platform"}, false, ""},
		{"own-platform", "linux/amd64", checkDTO.Response{State: "current", Platform: "linux/amd64"}, false, "current"},
		{"override", "linux/arm64", checkDTO.Response{State: "current", Platform: "linux/amd64", ContainerUpdates: map[string]*checkDTO.Response{"instance": {State: "current", Platform: "linux/arm64"}}}, false, "current"},
		// The agent's digest-consumer projection refuses another platform's result for this
		// container (read_policies.go); that refusal does not hide the proven mismatch.
		{"consumer-refusal", "linux/arm64", checkDTO.Response{State: "current", Platform: "linux/amd64", ContainerUpdates: map[string]*checkDTO.Response{"instance": {State: "unknown", Code: "update.check-unavailable", AuthState: "unknown"}}}, true, "unknown"},
		{"consumer-error", "linux/arm64", checkDTO.Response{State: "current", Platform: "linux/amd64", ContainerUpdates: map[string]*checkDTO.Response{"instance": {State: "error", Code: "registry.unavailable"}}}, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPolicyFixture(t)
			target := updateTarget{Kind: "container", ID: "app", Name: "app", ContainerID: "instance", Platform: tc.platform, Eligible: true}
			f.p.ports.targets = func(context.Context, string) ([]updateTarget, error) { return []updateTarget{target}, nil }
			seeded, err := f.p.store.Policy(t.Context(), "0", "example-registration", "app", "container")
			require.NoError(t, err)
			seeded, err = f.p.store.EnsureObservedPolicy(t.Context(), seeded)
			require.NoError(t, err)
			require.NoError(t, f.db.Model(&seeded).Update("candidates", `[{"imageRef":"registry.example.com/app:2"}]`).Error)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/environments/0/system/health" {
					w.WriteHeader(200)
					return
				}
				if r.URL.Path == "/api/app-version" {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(versionDTO.Info{AgentContractVersion: contract.AgentHubVersion, AgentContractFingerprint: contract.AgentHubFingerprint})
					return
				}
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, "/api/environments/0/image-updates/check", r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(base.ApiResponse[checkDTO.Response]{Success: true, Data: tc.response})
			}))
			t.Cleanup(receiver.Close)
			require.NoError(t, f.db.Create(&environment.Environment{BaseModel: database.BaseModel{ID: "remote-example"}, Name: "Example", ApiUrl: receiver.URL, Enabled: true, AccessToken: new("example")}).Error)
			envs := environment.NewEnvironmentService(f.db, receiver.Client(), nil, nil, f.s.deps.Settings, nil)
			f.p.ports.manualCheckContainer = f.s.manualPolicyContainerCheck(envs)
			router := echo.New()
			api := humaecho.NewWithGroup(router, router.Group("/api"), huma.DefaultConfig("manual", "v29"))
			api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
				next(huma.WithContext(ctx, context.WithValue(ctx.Context(), middleware.ContextKeyUserPermissions, authz.SudoPermissionSet())))
			})
			huma.Register(api, huma.Operation{OperationID: "check-manual", Method: http.MethodPost, Path: "/environments/{id}/updater/containers/{containerId}/check"}, (&UpdaterHandler{updaterService: f.s}).CheckContainerUpdate)
			// The policy is scoped to the same Direct host as the forwarded GET.
			require.NoError(t, f.db.Model(&seeded).Update("environment_id", "remote-example").Error)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/environments/remote-example/updater/containers/instance/check", nil))
			if tc.want == "" {
				require.Equal(t, 503, w.Code, w.Body.String())
			} else {
				require.Equal(t, 200, w.Code, w.Body.String())
				var out base.ApiResponse[imageDTO.UpdateInfo]
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
				require.Equal(t, tc.want, out.Data.State)
				if tc.mismatch {
					require.False(t, out.Data.HasUpdate)
					require.Equal(t, "update.check-unavailable", out.Data.Code)
				}
			}
			if tc.mismatch {
				var candidates string
				require.NoError(t, f.db.Model(&seeded).Select("candidates").Scan(&candidates).Error)
				require.Contains(t, candidates, "registry.example.com/app:2")
			}
		})
	}
}
