// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 drift-unavailable confirmation and full-set digest tests.

package project

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"gorm.io/gorm"

	projectDTO "github.com/florianfinn/docklet-next/types/project"
	"github.com/stretchr/testify/require"
)

// driftUnavailableDigest reads the digest the inventory projection would show.
func driftUnavailableDigest(t *testing.T, f *lifecycleFixture) string {
	t.Helper()
	p, err := f.service.GetProjectFromDatabaseByID(t.Context(), f.project.ID)
	require.NoError(t, err)
	model, _, err := f.service.loadComposeProjectForProject(t.Context(), p, nil)
	require.NoError(t, err)
	_, err = f.service.imageDrift(t.Context(), p, model)
	var unavailable *driftUnavailableError
	require.ErrorAs(t, err, &unavailable)
	return unavailable.digest(p)
}

// BW1.3/BW1.4: the echoed digest skips only the same unreadable fact; a recovered read
// applies the normal drift rules and the digest waives nothing.
func TestDriftUnavailableConfirmation(t *testing.T) {
	f := driftFixture(t)
	f.listFails = true
	digest := driftUnavailableDigest(t, f)
	lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, nil, ""), "compose.drift-unavailable")
	require.NoError(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, nil, digest))
	other := "0000000000000000000000000000000000000000000000000000000000000000"
	lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, nil, other), "compose.drift-unavailable")

	// The reason changes (the list recovers, the baseline read fails): the old digest refuses.
	f.listFails = false
	failing := true
	require.NoError(t, f.db.Callback().Query().Before("gorm:query").Register("drift-baseline-error", func(tx *gorm.DB) {
		if failing && tx.Statement.Table == (life.Baseline{}).TableName() {
			tx.AddError(errors.New("synthetic database failure"))
		}
	}))
	lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, nil, digest), "compose.drift-unavailable")

	// The read recovers with real drift: the drift-unavailable digest is no drift waiver.
	failing = false
	lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, nil, digest), "compose.image-drift")
}

// BW1.3: the digest binds the target identity.
func TestDriftUnavailableDigestBindsTarget(t *testing.T) {
	f := driftFixture(t)
	failure := &driftUnavailableError{Reason: "containers"}
	other := *f.project
	other.ID = "another-project"
	require.NotEqual(t, failure.digest(f.project), failure.digest(&other))
	file := &driftUnavailableError{Reason: "compose-file", File: "compose.yaml"}
	require.NotEqual(t, failure.digest(f.project), file.digest(f.project))
}

// BW2.1/BW2.2: a truncated row is confirmed by the full-set digest; duplicates and order do
// not matter; a new reference beyond the displayed four refuses.
func TestTruncatedDriftDigest(t *testing.T) {
	refs := []string{"r/a:1", "r/b:1", "r/c:1", "r/d:1", "r/e:1", "r/f:1"}
	row := serviceImageDrift{References: refs[:4], Truncated: true, Digest: runningRefsDigest(refs)}
	drift := map[string]serviceImageDrift{"app": row}
	full := []projectDTO.ImageDriftAcceptance{{Service: "app", RunningImageRefs: refs[:4], RunningImageRefsDigest: runningRefsDigest(refs)}}
	require.NoError(t, requireDriftRows(drift, nil, full))
	shown := []projectDTO.ImageDriftAcceptance{{Service: "app", RunningImageRefs: refs[:4], RunningImageRefsDigest: runningRefsDigest(refs[:4])}}
	lifecycleCode(t, requireDriftRows(drift, nil, shown), "compose.image-drift")
	// BW2.3: without a digest a truncated row stays unconfirmable.
	legacy := []projectDTO.ImageDriftAcceptance{{Service: "app", RunningImageRefs: refs[:4]}}
	lifecycleCode(t, requireDriftRows(drift, nil, legacy), "compose.image-drift")
	grown := map[string]serviceImageDrift{"app": {References: refs[:4], Truncated: true, Digest: runningRefsDigest(append(refs, "r/g:1"))}}
	lifecycleCode(t, requireDriftRows(grown, nil, full), "compose.image-drift")
}

// BW2.1: the producer digests the full sorted distinct set before the display cut.
func TestTruncatedDriftProducerDigest(t *testing.T) {
	f := driftFixture(t)
	base := f.workloads["app"]
	for i, ref := range []string{"registry.example.com/x:6", "registry.example.com/x:2", "registry.example.com/x:5", "registry.example.com/x:1", "registry.example.com/x:3", "registry.example.com/x:4", "registry.example.com/x:2"} {
		key := fmt.Sprintf("app-replica-%d", i)
		f.workloads[key] = lifecycleWorkload{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(key))), Service: "app", Project: base.Project, Reference: ref, ImageID: lifecycleOldID, Running: true}
	}
	row := readDrift(t, f)["app"]
	require.True(t, row.Truncated)
	require.Len(t, row.References, 4)
	want := []string{"registry.example.com/external:2", "registry.example.com/x:1", "registry.example.com/x:2", "registry.example.com/x:3", "registry.example.com/x:4", "registry.example.com/x:5", "registry.example.com/x:6"}
	require.Equal(t, runningRefsDigest(want), row.Digest)
}

// BW1.2: a drift-unavailable confirmation never waives the recorded --env-file attribution;
// BW1.9: a drift-unavailable refusal is recorded on the run so the dialog can open.
func TestDriftUnavailableConsentKeepsAttributionAndRecordsCode(t *testing.T) {
	f := newLifecycleFixture(t)
	f.establishBaseline()
	f.mu.Lock()
	f.listFails = true
	f.mu.Unlock()
	f.normalDeploy = true
	command := deployPointCommand(f, activity.RuntimeRedeployProject)
	command.Options.Deploy.DriftUnavailableAccepted = strings.Repeat("a", 64)
	admitted, err := f.runtime.Admit(t.Context(), command)
	require.NoError(t, err)
	out := f.wait(admitted)
	require.NotNil(t, out.ImageLifecycle)
	require.Equal(t, attributionCode, out.ImageLifecycle.Code)

	d := driftFixture(t)
	failDriftDockerList(t, d)
	result := runDeployPoint(t, d, activity.RuntimeRedeployProject)
	require.NotNil(t, result.ImageLifecycle)
	require.Equal(t, "compose.drift-unavailable", result.ImageLifecycle.Code)
}
