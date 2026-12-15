// Source: docklet-next/issues/655
// Revision: c1a47f59fd9744fd1e55f05841bedc2f3fcd71c3
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original proofs that an update run lists every deployed service before its first pin pull and credits a pin pull only to its service.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The deploy set (selected services plus restart dependents) is known before
// image selection, so the first pull frame already carries every row.
func TestLifecycleUpdateListsServiceRowsBeforeFirstPull(t *testing.T) {
	for _, c := range []struct {
		name     string
		services []string
		rows     []string
	}{{"stack", nil, []string{"app", "other", "side"}}, {"service", []string{"app"}, []string{"app", "side"}}} {
		t.Run(c.name, func(t *testing.T) {
			f := restartDependentFixture(t)
			addLifecycleService(t, f, "other", "registry.example.com/other:1.0.0", lifecycleOldID, "")
			intent := f.intent("rebuild")
			intent.Request.Services = c.services
			var mu sync.Mutex
			var latest map[string]any
			reporter := projects.NewDeployReporter(func(string, bool) {}, func(p map[string]any) {
				if metadata, ok := p["deployServices"].(map[string]any); ok {
					mu.Lock()
					latest = metadata
					mu.Unlock()
				}
			}, time.Now)
			var atFirstPull []string
			f.onPull = func() {
				if atFirstPull != nil {
					return
				}
				reporter.Flush(true)
				mu.Lock()
				defer mu.Unlock()
				atFirstPull = []string{}
				if latest != nil {
					for _, row := range latest["services"].([]map[string]any) {
						atFirstPull = append(atFirstPull, row["name"].(string))
					}
				}
			}
			ctx := projects.WithDeployReporter(dto.WithObservedExecution(t.Context(), dto.ObservedExecution{Mode: "manual"}), reporter)
			_, err := f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator", Username: "operator"})
			require.NoError(t, err)
			require.Equal(t, c.rows, atFirstPull)
		})
	}
}

// A planned row that shares the pin reference is not credited with the updated service's pull.
func TestLifecycleUpdatePinPullCreditsOnlyItsService(t *testing.T) {
	f := newLifecycleFixture(t)
	f.pullTrailer = "Downloaded newer image"
	pin := "registry.example.com/app@" + lifecycleDigest
	addLifecycleService(t, f, "side", pin, lifecycleNewID, "    depends_on:\n      app:\n        condition: service_started\n        restart: true\n")
	intent := f.intent("rebuild")
	intent.Request.Services = []string{"app"}
	var patch map[string]any
	reporter := projects.NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	ctx := projects.WithDeployReporter(dto.WithObservedExecution(t.Context(), dto.ObservedExecution{Mode: "manual"}), reporter)
	_, err := f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator", Username: "operator"})
	require.NoError(t, err)
	require.Positive(t, f.pulls)
	reporter.Flush(true)
	rows := map[string]map[string]any{}
	for _, row := range patch["deployServices"].(map[string]any)["services"].([]map[string]any) {
		rows[row["name"].(string)] = row
	}
	require.Len(t, rows, 2)
	require.Equal(t, "pulled", rows["app"]["image"])
	require.NotEqual(t, "pulled", rows["side"]["image"])
}

// addLifecycleService appends a running service to the fixture's compose file and workloads.
func addLifecycleService(t *testing.T, f *lifecycleFixture, name, ref, imageID, extra string) {
	t.Helper()
	path := filepath.Join(f.project.Path, "compose.yaml")
	current, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(string(current)+"  "+name+":\n    image: "+ref+"\n"+extra), 0600))
	w := f.workloads["app"]
	w.ID = strings.Repeat(string(rune('0'+len(f.workloads))), 64)
	w.Service = name
	w.Reference = ref
	w.ImageID = imageID
	f.tags[ref] = imageID
	f.workloads[name] = w
	f.establishBaseline()
}
