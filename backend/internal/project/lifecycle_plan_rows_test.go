// Source: docklet-next/issues/655
// Revision: c1a47f59fd9744fd1e55f05841bedc2f3fcd71c3
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original proof that an update run lists every deployed service before its first pin pull.

package project

import (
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
	for name, services := range map[string][]string{"stack": nil, "service": {"app"}} {
		t.Run(name, func(t *testing.T) {
			f := restartDependentFixture(t)
			intent := f.intent("rebuild")
			intent.Request.Services = services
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
			require.Equal(t, []string{"app", "side"}, atFirstPull)
		})
	}
}
