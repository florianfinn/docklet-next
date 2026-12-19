// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original image drift producer, guard and read-path tests.

package project

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/stretchr/testify/require"
	updatertypes "go.getarcane.app/updater/types"
)

const driftSource = "services:\n  app:\n    image: ${DRIFT_IMAGE:-registry.example.com/app:1.0.0}\n"

func driftFixture(t *testing.T) *lifecycleFixture {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(driftSource), 0600))
	w := f.workloads["app"]
	w.Reference = "registry.example.com/external:2"
	f.workloads["app"] = w
	return f
}
func readDrift(t *testing.T, f *lifecycleFixture) map[string]serviceImageDrift {
	t.Helper()
	p, err := f.service.GetProjectFromDatabaseByID(t.Context(), f.project.ID)
	require.NoError(t, err)
	model, _, err := f.service.loadComposeProjectForProject(t.Context(), p, nil)
	require.NoError(t, err)
	rows, err := f.service.imageDrift(t.Context(), p, model)
	require.NoError(t, err)
	return rows
}
func TestImageDriftProducer(t *testing.T) {
	t.Run("external variable no baseline", func(t *testing.T) {
		f := driftFixture(t)
		require.Equal(t, []string{"registry.example.com/external:2"}, readDrift(t, f)["app"].References)
	})
	t.Run("literal edit", func(t *testing.T) {
		f := driftFixture(t)
		require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(lifecycleOriginal), 0600))
		require.Empty(t, readDrift(t, f))
	})
	t.Run("recorded baseline", func(t *testing.T) {
		f := driftFixture(t)
		require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: registry.example.com/external:2\n"), 0600))
		snapshot := f.establishBaseline()
		require.Equal(t, "registry.example.com/external:2", snapshot.Services["app"].Reference)
		require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(driftSource), 0600))
		require.NotEmpty(t, readDrift(t, f), "a selected fallback does not inherit the baseline exemption")
	})
	t.Run("inspect ID summary", func(t *testing.T) {
		f := driftFixture(t)
		w := f.workloads["app"]
		w.SummaryImage = lifecycleOldID
		f.workloads["app"] = w
		require.Equal(t, []string{w.Reference}, readDrift(t, f)["app"].References)
	})
	t.Run("skip ID inspect", func(t *testing.T) {
		f := driftFixture(t)
		w := f.workloads["app"]
		w.Reference = lifecycleOldID
		f.workloads["app"] = w
		require.Empty(t, readDrift(t, f))
	})
	t.Run("replicas bounded and attributed", func(t *testing.T) {
		f := driftFixture(t)
		for i := 0; i < 6; i++ {
			w := f.workloads["app"]
			w.ID = fmt.Sprintf("%064d", i)
			w.Reference = fmt.Sprintf("registry.example.com/external:%d", i)
			w.Running = false
			f.workloads[fmt.Sprint(i)] = w
		}
		for _, kind := range []string{"orphan", "oneoff", "other-project"} {
			w := f.workloads["app"]
			w.ID = kind
			w.Reference = "registry.example.com/aaa:0"
			if kind == "orphan" {
				w.Service = "orphan"
			}
			if kind == "oneoff" {
				w.OneOff = true
			}
			if kind == "other-project" {
				w.Project = "other"
			}
			f.workloads[kind] = w
		}
		row := readDrift(t, f)["app"]
		require.True(t, row.Truncated)
		require.Equal(t, []string{"registry.example.com/external:0", "registry.example.com/external:1", "registry.example.com/external:2", "registry.example.com/external:3"}, row.References)
	})
	t.Run("mixed known and external replicas", func(t *testing.T) {
		f := driftFixture(t)
		w := f.workloads["app"]
		w.ID = "known-replica"
		w.Reference = "registry.example.com/app:1.0.0"
		f.workloads["known"] = w
		require.Equal(t, []string{"registry.example.com/app:1.0.0", "registry.example.com/external:2"}, readDrift(t, f)["app"].References)
	})
	t.Run("missing client fails observation", func(t *testing.T) {
		f := driftFixture(t)
		model, _, err := f.service.loadComposeProjectForProject(t.Context(), f.project, nil)
		require.NoError(t, err)
		f.service.dockerService = nil
		_, err = f.service.imageDrift(t.Context(), f.project, model)
		var unavailable *driftUnavailableError
		require.ErrorAs(t, err, &unavailable)
		require.Equal(t, "containers", unavailable.Reason)
	})
	t.Run("list error fails guard", func(t *testing.T) {
		f := driftFixture(t)
		f.listFails = true
		require.Error(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, nil, ""))
	})
	t.Run("inspect error fails guard", func(t *testing.T) {
		f := driftFixture(t)
		w := f.workloads["app"]
		w.SummaryImage = lifecycleOldID
		f.workloads["app"] = w
		f.containerInspectFails = true
		require.Error(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, nil, ""))
	})
}
func TestImageDriftReferenceNormalization(t *testing.T) {
	for _, pair := range [][2]string{{"postgres:16", "docker.io/library/postgres:16"}, {"nginx", "docker.io/library/nginx:latest"}, {"nginx@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "docker.io/library/nginx@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}} {
		require.Equal(t, normalizedDriftReference(pair[0]), normalizedDriftReference(pair[1]))
	}
	require.NotEqual(t, normalizedDriftReference("nginx:1"), normalizedDriftReference("nginx:2"))
}
func TestImageDriftAcceptance(t *testing.T) {
	f := driftFixture(t)
	accepted := []projectDTO.ImageDriftAcceptance{{Service: "app", RunningImageRefs: []string{"registry.example.com/external:2"}}}
	require.NoError(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, accepted, ""))
	w := f.workloads["app"]
	w.Reference = "registry.example.com/external:3"
	f.workloads["app"] = w
	lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, accepted, ""), "compose.image-drift")
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(driftSource+"  sibling:\n    image: registry.example.com/side:1\n"), 0600))
	require.NoError(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, []string{"sibling"}, nil, ""))
}
func TestImageDriftRefusesBeforeEffects(t *testing.T) {
	for _, op := range []string{"deploy", "update", "services", "source-edit"} {
		t.Run(op, func(t *testing.T) {
			f := driftFixture(t)
			before := lifecycleFile(t, f, "compose.yaml")
			var err error
			switch op {
			case "deploy":
				_, err = f.service.PrepareDeployPoint(t.Context(), f.project.ID, "refused", f.registration)
			case "update":
				_, current, e := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
				require.NoError(t, e)
				_, err = f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision, Services: []string{"app"}})
			case "services":
				err = f.service.UpdateProjectServices(t.Context(), f.project.ID, []string{"app"}, user.Actor{ID: "operator"}, false)
			case "source-edit":
				err = f.service.UpdateProjectServiceImages(t.Context(), f.project.ID, map[string]updatertypes.ServiceImageChange{"app": {ExpectedRef: "registry.example.com/app:1.0.0", TargetRef: "registry.example.com/app:3"}}, user.Actor{ID: "operator"})
			}
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.Equal(t, "compose.image-drift", problem.Problem.Code)
			require.Equal(t, before, lifecycleFile(t, f, "compose.yaml"))
			require.Zero(t, f.deploys)
			require.Zero(t, f.pulls)
			require.Zero(t, f.tagWrites)
			require.Empty(t, lifecyclePoints(t, f))
			var count int64
			require.NoError(t, f.db.Model(&life.Run{}).Count(&count).Error)
			require.Zero(t, count)
			release, e := f.service.imageService.ImageGuard().Acquire(context.Background())
			require.NoError(t, e)
			release()
		})
	}
}

func TestImageDriftRestoreAllowed(t *testing.T) {
	f := newLifecycleFixture(t)
	baseline := f.establishBaseline()
	point, err := f.service.lifecycleStore().Prepare(t.Context(), baseline, "restore-source", "", "settled")
	require.NoError(t, err)
	require.NoError(t, f.service.lifecyclePinPoint(t.Context(), point, baseline))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(driftSource), 0600))
	w := f.workloads["app"]
	w.Reference = "registry.example.com/external:2"
	f.workloads["app"] = w
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: point.ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	require.NotNil(t, intent)
}

// A whole-stack update deploys the full model with forced recreation, so a drifted service
// refuses it even when only a sibling has a candidate.
func TestImageDriftWholeUpdateRefuses(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(driftSource+"  sibling:\n    image: registry.example.com/side:1\n"), 0600))
	current := f.establishBaseline()
	w := f.workloads["app"]
	w.Reference = "registry.example.com/external:2"
	f.workloads["app"] = w
	f.service.SetLifecycleChecker(func(context.Context, string) (*projectDTO.UpdateInfo, error) {
		return &projectDTO.UpdateInfo{ServiceUpdates: map[string]projectDTO.ServiceUpdateInfo{
			"app":     {RunningImageRefs: []string{w.Reference}},
			"sibling": {ImageRef: "registry.example.com/side:1", UpdateInfo: &imageDTO.UpdateInfo{HasUpdate: true}},
		}}, nil
	})
	_, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision})
	lifecycleCode(t, err, "compose.image-drift")
	require.Zero(t, f.pulls)
	require.Zero(t, f.deploys)
	require.Empty(t, lifecyclePoints(t, f))
}

// A selected Compose up also recreates depends_on dependencies and restart dependents, so
// selecting a sibling of a drifted service refuses as well.
func TestImageDriftScopeFollowsComposeRecreation(t *testing.T) {
	for name, source := range map[string]string{
		"dependency":        driftSource + "  sibling:\n    image: registry.example.com/side:1\n    depends_on: [app]\n",
		"restart-dependent": "services:\n  app:\n    image: ${DRIFT_IMAGE:-registry.example.com/app:1.0.0}\n    depends_on:\n      sibling:\n        condition: service_started\n        restart: true\n  sibling:\n    image: registry.example.com/side:1\n",
	} {
		t.Run(name, func(t *testing.T) {
			f := driftFixture(t)
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
			lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, []string{"sibling"}, nil, ""), "compose.image-drift")
		})
	}
	f := driftFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(driftSource+"  sibling:\n    image: registry.example.com/side:1\n"), 0600))
	require.NoError(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, []string{"sibling"}, nil, ""), "an unrelated sibling stays updatable")
}

func TestImageDriftPreservesOtherServiceMerge(t *testing.T) {
	f := driftFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(driftSource+"  first:\n    image: registry.example.com/shared:1\n  second:\n    image: registry.example.com/shared:1\n"), 0600))
	p, err := f.service.GetProjectFromDatabaseByID(t.Context(), f.project.ID)
	require.NoError(t, err)
	model, _, err := f.service.loadComposeProjectForProject(t.Context(), p, nil)
	require.NoError(t, err)
	checked := time.Unix(1, 0)
	summary := &projectDTO.UpdateInfo{PolicyCode: "update.check-unavailable", ServiceUpdates: map[string]projectDTO.ServiceUpdateInfo{
		"app":    {ImageRef: "registry.example.com/app:1.0.0", UpdateInfo: &imageDTO.UpdateInfo{State: "local", CheckTime: checked}},
		"first":  {ImageRef: "registry.example.com/shared:1", UpdateInfo: &imageDTO.UpdateInfo{HasUpdate: true, CheckTime: checked}},
		"second": {ImageRef: "registry.example.com/shared:1", UpdateInfo: &imageDTO.UpdateInfo{CheckTime: checked}},
	}}
	f.service.attachImageDrift(t.Context(), p, model, &summary)
	require.Equal(t, 1, summary.ImageCount)
	require.Equal(t, 1, summary.CheckedImageCount)
	require.True(t, summary.HasUpdate)
	require.Equal(t, 1, summary.ImagesWithUpdates)
	require.EqualValues(t, "update.check-unavailable", summary.PolicyCode)
}

func TestImageDriftSelectedProfileGuard(t *testing.T) {
	f := driftFixture(t)
	source := "services:\n  app:\n    profiles: [optional]\n    image: ${DRIFT_IMAGE:-registry.example.com/app:1.0.0}\n  sibling:\n    image: registry.example.com/side:1\n"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
	lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, []string{"app"}, nil, ""), "compose.image-drift")
}

func TestImageDriftTruncatedConsentRefuses(t *testing.T) {
	f := driftFixture(t)
	for i := 0; i < 5; i++ {
		w := f.workloads["app"]
		w.ID = fmt.Sprintf("%064d", i)
		w.Reference = fmt.Sprintf("registry.example.com/external:%d", i)
		f.workloads[fmt.Sprint(i)] = w
	}
	row := readDrift(t, f)["app"]
	require.True(t, row.Truncated)
	lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, []string{"app"}, []projectDTO.ImageDriftAcceptance{{Service: "app", RunningImageRefs: row.References}}, ""), "compose.image-drift")
}

// A stack deployed outside Docklet has no baseline; its update still names the drift first.
func TestImageDriftWholeUpdateWithoutBaseline(t *testing.T) {
	f := driftFixture(t)
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	_, err = f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision})
	lifecycleCode(t, err, "compose.image-drift")
}
