// Source: docklet-next/issues/655
// Revision: 855c6a7f46fb9a7e2f4c3cc875b9f6e6d70e405d
// Retrieved: 2026-11-26
// License: Apache-2.0
// Deviations: Original proof that automatic recovery keeps the update run's service rows.

package project

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

func TestObservedStackRecoveryKeepsUpdateServiceRows(t *testing.T) {
	f, _ := observedStackFixture(t)
	intent := observedStackIntent(t, f, "manual", "version")
	var patch map[string]any
	reporter := projects.NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	var observed []bool
	f.up = func(ctx context.Context, _ *compose.Project) error {
		attempt := projects.DeployReporterFromContext(ctx)
		observed = append(observed, attempt != nil)
		// A recovery deploy reporting through the run's reporter would overwrite this failure.
		attempt.On(api.Resource{ID: "Container example-stack-app-1", Text: api.StatusStarted, Status: api.Done})
		if f.deploys == 1 {
			attempt.On(api.Resource{ID: "Container example-stack-app-1", Text: "boom", Status: api.Error})
			return errors.New("synthetic deploy failure")
		}
		return nil
	}
	ctx := projects.WithDeployReporter(dto.WithObservedExecution(t.Context(), dto.ObservedExecution{Mode: "manual"}), reporter)
	_, _ = f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator", Username: "operator"})
	require.Equal(t, 2, f.deploys, "the failed update must enter automatic recovery")
	require.Equal(t, []bool{true, false}, observed, "only the update attempt reports service rows")
	reporter.Flush(true)
	rows := patch["deployServices"].(map[string]any)["services"].([]map[string]any)
	require.Len(t, rows, 1)
	require.Equal(t, "error", rows[0]["health"], "the failed attempt's evidence stays on the row")
}

// An update switches the updated service's image, so its row reads "New image" whether the pin was
// downloaded or already local. The fixture emits status messages without layer IDs, so
// neither successful pull gains a download segment.
func TestLifecycleUpdateCreditsFrameFreePinPull(t *testing.T) {
	for _, trailer := range []string{"Downloaded newer image", "Image is up to date"} {
		t.Run(trailer, func(t *testing.T) { lifecycleUpdatePinPullRow(t, trailer) })
	}
}

func TestLifecyclePinReaderReportsRawLayerOnBoundService(t *testing.T) {
	f, _ := observedStackFixture(t)
	intent := observedStackIntent(t, f, "manual", "version")
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.serve(w, r)
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/images/create") {
			_, _ = io.WriteString(w, "\n"+`{"id":"abcdef012345","status":"Downloading","progressDetail":{"current":5,"total":20}}`)
		}
	}))
	t.Cleanup(daemon.Close)
	cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.48"), client.WithHTTPClient(daemon.Client()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	f.daemon.Client = cli

	var patches []map[string]any
	reporter := projects.NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patches = append(patches, p) }, time.Now)
	ctx := projects.WithDeployReporter(dto.WithObservedExecution(t.Context(), dto.ObservedExecution{Mode: "manual"}), reporter)
	_, err = f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator", Username: "operator"})
	require.NoError(t, err)
	require.NotEmpty(t, patches, "the reader must report before a final flush")
	rows := patches[0]["deployServices"].(map[string]any)["services"].([]map[string]any)
	require.Len(t, rows, 1)
	require.Equal(t, "app", rows[0]["name"])
	require.Equal(t, map[string]any{"layersDone": 0, "layersTotal": 1, "bytesDone": int64(5), "bytesTotal": int64(20)}, rows[0]["pull"])
}

func lifecycleUpdatePinPullRow(t *testing.T, trailer string) {
	f, _ := observedStackFixture(t)
	f.pullTrailer = trailer
	intent := observedStackIntent(t, f, "manual", "version")
	var patch map[string]any
	reporter := projects.NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	ctx := projects.WithDeployReporter(dto.WithObservedExecution(t.Context(), dto.ObservedExecution{Mode: "manual"}), reporter)
	_, err := f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator", Username: "operator"})
	require.NoError(t, err)
	require.Positive(t, f.pulls)
	reporter.Flush(true)
	rows := patch["deployServices"].(map[string]any)["services"].([]map[string]any)
	require.Len(t, rows, 1)
	require.Equal(t, "pulled", rows[0]["image"])
	require.NotContains(t, rows[0], "pull")
}

// A3b (candidate run): before a pin pull fails, the daemon can send "Already exists" for the
// image digest's short ID with hidden counts. A failed attempt shows no completed download.
func TestLifecycleFailedPinPullShowsNoCompletedDownload(t *testing.T) {
	f, _ := observedStackFixture(t)
	intent := observedStackIntent(t, f, "manual", "version")
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/images/create") {
			_, _ = io.WriteString(w, `{"status":"Already exists","progressDetail":{"hidecounts":true},"id":"db10411e9a34"}`+"\n"+`{"errorDetail":{"message":"manifest unknown"},"error":"manifest unknown"}`+"\n")
			return
		}
		f.serve(w, r)
	}))
	t.Cleanup(daemon.Close)
	cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.48"), client.WithHTTPClient(daemon.Client()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	f.daemon.Client = cli

	var patch map[string]any
	reporter := projects.NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	ctx := projects.WithDeployReporter(dto.WithObservedExecution(t.Context(), dto.ObservedExecution{Mode: "manual"}), reporter)
	_, err = f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator", Username: "operator"})
	require.Error(t, err)
	reporter.Flush(true)
	require.NotNil(t, patch)
	rows := patch["deployServices"].(map[string]any)["services"].([]map[string]any)
	require.Len(t, rows, 1)
	require.NotContains(t, rows[0], "pull", "a failed pin pull attempt must not show a completed download")
}
