// Source: docklet-next/docs/design/image-versions-and-variable-updates.md
// Revision: fe164fe9fa4926915063cc6f0b0c9848c71ef21a
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original default policy selection and executor effect regression tests. M60 #841: stable version defaults, explicit automatic version eligibility and regression evidence.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	compose "github.com/compose-spec/compose-go/v2/types"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"

	"github.com/florianfinn/docklet-next/backend/internal/stability/stabilitytest"
	a "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

// The runtime dispatch supplies scheduled authority, never the observation.
func TestScheduledDefaultVersionsMixedExecutor(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "label"}[explicit], func(t *testing.T) {
			source := strings.Replace(serviceScopeSource, "    depends_on: [stopped]\n", "", 1)
			if explicit {
				source = strings.Replace(source, "  app:\n", "  app:\n    labels:\n      com.getarcaneapp.arcane.updater.strategy: auto\n", 1)
			}
			f := serviceScopeFixture(t, source)
			f.establishBaseline()
			f.service.UseObservationClock(stabilitytest.NewClock())
			intent := f.intent("version")
			intent.Request.Services = []string{"app", "running", "stopped"}
			for _, name := range []string{"running", "stopped"} {
				intent.Selections = append(intent.Selections, dto.ImageSelection{Service: name, SourceReference: "registry.example.com/side:1.0.0", Reference: "registry.example.com/side:1.0.0", Digest: lifecycleDigest, ImageID: lifecycleNewID, Platform: "linux/amd64", Kind: "rebuild"})
			}
			serviceScopePolicy(t, f, intent)
			out := f.wait(f.admit(intent))
			require.Equal(t, a.StatusSuccess, out.Status, "%+v", out.ImageLifecycle)
			if explicit {
				require.Equal(t, "registry.example.com/app:1.1.0", f.workloads["app"].Reference)
			} else {
				require.Equal(t, "registry.example.com/app:1.0.0", f.workloads["app"].Reference)
				require.Equal(t, lifecycleOldID, f.workloads["app"].ImageID)
			}
			require.Equal(t, lifecycleNewID, f.workloads["running"].ImageID)
			require.Len(t, out.ImageLifecycle.Applied, map[bool]int{false: 2, true: 3}[explicit])
		})
	}
}

func TestDefaultVersionPreflightUsesCurrentLabels(t *testing.T) {
	for _, mode := range []string{"manual", "scheduled", "removed"} {
		t.Run(mode, func(t *testing.T) {
			tc := patternTagCases(t)[3]
			f, _, _, source, _ := newPatternTagStack(t, tc)
			if mode != "scheduled" {
				source = strings.Replace(source, "    labels:\n      com.getarcaneapp.arcane.updater.strategy: tag\n", "", 1)
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
			}
			current := f.establishBaseline()
			ctx := t.Context()
			if mode != "manual" {
				ctx = dto.WithObservedExecution(ctx, dto.ObservedExecution{Mode: "scheduled"})
			}
			intent, err := f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision})
			if mode == "removed" {
				lifecycleCode(t, err, "update.auto-excluded")
				require.Nil(t, intent)
			} else {
				require.NoError(t, err)
				require.Len(t, intent.Selections, 1)
				require.Equal(t, "version", intent.Selections[0].Kind)
			}
			require.Zero(t, f.pulls)
			require.Zero(t, f.deploys)
		})
	}
}

// Expected manifests are an established age gate even when K-1 also excludes a candidate.
func TestDefaultPolicyVersionMinimumAgePrecedence(t *testing.T) {
	current := &life.Snapshot{Model: &compose.Project{Services: compose.Services{"app": {}}}}
	intent := &dto.LifecycleIntent{Request: dto.LifecycleRequest{Service: "app"}, Selections: []dto.ImageSelection{{Service: "app", Reference: "registry.example.com/app:1.1.0", Platform: "linux/amd64", Digest: lifecycleDigest, Kind: "version"}}}
	ctx := dto.WithObservedExecution(t.Context(), dto.ObservedExecution{Mode: "scheduled", Expected: []dto.ExpectedCandidate{{Service: "app", Manifest: "sha256:" + strings.Repeat("a", 64)}}})
	filtered, err := filterLifecycleCandidates(ctx, current, intent)
	lifecycleCode(t, err, "update.minimum-age")
	require.Nil(t, filtered)
}

func TestPostNarrowingBoundaryBothEntrypoints(t *testing.T) {
	for _, entry := range []string{"preflight", "observed"} {
		t.Run(entry, func(t *testing.T) {
			f, _, _, _, _ := newPatternTagStack(t, patternTagCases(t)[3])
			current := f.establishBaseline()
			request := dto.LifecycleRequest{ExpectedRevision: current.SavedRevision}
			intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, request)
			require.NoError(t, err)
			ctx := dto.WithObservedExecution(t.Context(), dto.ObservedExecution{Mode: "scheduled", Expected: []dto.ExpectedCandidate{{Service: "app", Manifest: "sha256:" + strings.Repeat("f", 64)}}})
			if entry == "preflight" {
				_, err = f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, request)
			} else {
				_, err = filterLifecycleCandidates(ctx, current, intent)
			}
			lifecycleCode(t, err, "update.minimum-age")
			require.Zero(t, f.pulls)
			require.Zero(t, f.deploys)
		})
	}
}
