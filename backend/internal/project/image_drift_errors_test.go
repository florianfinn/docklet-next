// Source: docklet-next/issues/820
// Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original drift observation error coverage at runtime and HTTP boundaries.

package project

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

func driftObservationContext(ctx context.Context) context.Context {
	return projects.WithComposeContainerLabels(ctx, func(context.Context) ([]map[string]string, error) { return nil, nil })
}

func TestImageDriftObservationFailureReceipt(t *testing.T) {
	f := driftFixture(t)
	// Recorded-input discovery succeeds; only the drift producer's Docker list fails.
	failDriftDockerList(t, f)
	result := runDeployPoint(t, f, activity.RuntimeDeployProject)
	require.Equal(t, activityDTO.StatusFailed, result.Status)
	require.NotNil(t, result.ImageLifecycle)
	require.Equal(t, "compose.drift-unavailable", result.ImageLifecycle.Code)
	require.Equal(t, 503, result.ImageLifecycle.HTTPStatus)
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "synthetic daemon failure")
	require.Zero(t, f.deploys)
}

func TestImageDriftObservationFailureUpdateHTTP(t *testing.T) {
	f := driftFixture(t)
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	h, err := activity.NewRuntimeHTTPService(f.runtime, activity.RuntimeHTTPPorts{
		ApplicationContext: t.Context(),
		Store:              func(context.Context, string) (activity.RuntimeStoreBinding, error) { return f.binding, nil },
		PrepareTarget: func(_ context.Context, _ string, target activity.RuntimeTarget) (activity.RuntimeResolvedTarget, error) {
			return activity.RuntimeResolvedTarget{Target: target}, nil
		},
		PrepareLifecycle: func(ctx context.Context, _ string, target activity.RuntimeTarget, _ activity.RuntimeStoreBinding, request dto.LifecycleRequest) (*dto.LifecycleIntent, error) {
			return f.service.PrepareImageLifecycle(driftObservationContext(ctx), target.ID, f.registration, request)
		},
	})
	require.NoError(t, err)
	h.SetReady(true)
	router := echo.New()
	api := humaecho.NewWithGroup(router, router.Group("/api"), huma.DefaultConfig("drift", "test"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		grants := authz.NewPermissionSet()
		for _, right := range []string{authz.PermProjectsDeploy, authz.PermActivitiesRead, authz.PermProjectsUpdate, authz.PermImagesPull, authz.PermImageUpdatesCheck} {
			grants.AddEnv("0", right)
		}
		c := context.WithValue(ctx.Context(), middleware.ContextKeyUserPermissions, grants)
		c = context.WithValue(c, user.CurrentUserContextKey{}, &user.Actor{ID: "operator", Username: "operator"})
		next(huma.WithContext(ctx, c))
	})
	activity.RegisterImageLifecycle(api, f.activity)
	failDriftDockerList(t, f)
	request := httptest.NewRequest("POST", "/api/environments/0/updater/projects/"+f.project.ID+"/update", strings.NewReader(`{"expectedRevision":"`+current.SavedRevision+`"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", uuid.NewString())
	request.Header.Set("Prefer", "respond-async")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, 503, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "compose.drift-unavailable")
	require.NotContains(t, response.Body.String(), "synthetic daemon failure")
	var receipts int64
	require.NoError(t, f.db.Table("runtime_receipts").Count(&receipts).Error)
	require.Zero(t, receipts)
}

func TestImageDriftObservationErrorsNeutral(t *testing.T) {
	reasons := map[string]string{"file": "compose-file", "yaml": "compose-file", "baseline": "baseline", "owners": "containers", "list": "containers", "inspect": "containers"}
	for _, kind := range []string{"file", "yaml", "baseline", "owners", "list", "inspect"} {
		t.Run(kind, func(t *testing.T) {
			f := driftFixture(t)
			ctx := driftObservationContext(t.Context())
			model, _, err := f.service.loadComposeProjectForProject(ctx, f.project, nil)
			require.NoError(t, err)
			switch kind {
			case "file":
				require.NoError(t, os.Remove(model.ComposeFiles[0]))
			case "yaml":
				require.NoError(t, os.WriteFile(model.ComposeFiles[0], []byte("services: ["), 0600))
			case "baseline", "owners":
				require.NoError(t, f.db.Callback().Query().Before("gorm:query").Register("drift-query-error", func(tx *gorm.DB) {
					table := "projects"
					if kind == "baseline" {
						table = (life.Baseline{}).TableName()
					}
					if tx.Statement.Table == table {
						tx.AddError(errors.New("synthetic database failure"))
					}
				}))
			case "list":
				f.listFails = true
			case "inspect":
				workload := f.workloads["app"]
				workload.SummaryImage = lifecycleOldID
				f.workloads["app"] = workload
				f.containerInspectFails = true
			}
			_, err = f.service.imageDrift(ctx, f.project, model)
			// BW1.1: each failure names its reason; the text carries no internal detail.
			var unavailable *driftUnavailableError
			require.ErrorAs(t, err, &unavailable)
			require.Equal(t, reasons[kind], unavailable.Reason)
			if kind == "file" || kind == "yaml" {
				require.Equal(t, "compose.yaml", unavailable.File)
			} else {
				require.Empty(t, unavailable.File)
			}
			require.NotContains(t, err.Error(), "synthetic")
			require.NotContains(t, err.Error(), f.project.Path)
		})
	}
}

// Other Docker observations stay live so failures originate inside imageDrift.
func failDriftDockerList(t *testing.T, f *lifecycleFixture) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/containers/json") && strings.Contains(r.URL.Query().Get("filters"), `"com.docker.compose.project"`) {
			http.Error(w, "synthetic daemon failure", 500)
			return
		}
		f.serve(w, r)
	}))
	t.Cleanup(server.Close)
	f.service.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, server)}
}
