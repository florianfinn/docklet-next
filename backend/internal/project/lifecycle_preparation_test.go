// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 producer proof of per-service preparation attribution (B1.9).

package project

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity/preparation"
	registryService "github.com/florianfinn/docklet-next/backend/internal/registry"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/google/go-containerregistry/pkg/name"
	registryServer "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/require"
)

const preparationKey = "0b7c6f2e-5d1a-4c3b-9a8e-1f2d3c4b5a69"

// preparationStack runs app, db and side from a local registry that serves only app.
func preparationStack(t *testing.T) (*lifecycleFixture, string) {
	f := newLifecycleFixture(t)
	server := httptest.NewServer(registryServer.New())
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "http://")
	img, err := mutate.ConfigFile(empty.Image, &v1.ConfigFile{OS: "linux", Architecture: "amd64"})
	require.NoError(t, err)
	tag, err := name.NewTag(host+"/app:1.0.0", name.Insecure)
	require.NoError(t, err)
	require.NoError(t, remote.Write(tag, img, remote.WithContext(t.Context())))
	require.NoError(t, f.db.Create(&registryService.ContainerRegistry{URL: server.URL, Enabled: true, Insecure: true, RegistryType: "generic"}).Error)
	source := "services:\n"
	for i, service := range []string{"app", "db", "side"} {
		ref := host + "/" + service + ":1.0.0"
		source += "  " + service + ":\n    image: " + ref + "\n"
		f.tags[ref] = lifecycleOldID
		w := f.workloads["app"]
		w.Service, w.Reference = service, ref
		if service != "app" {
			w.ID = strings.Repeat(string(rune('1'+i)), 64)
		}
		f.workloads[service] = w
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
	return f, f.establishBaseline().SavedRevision
}

// preparationChecker answers like the real checker and emits its events in
// service order: checking, then failed, update or current.
func preparationChecker(rows map[string]*imageDTO.UpdateInfo, refusal error) func(context.Context, string) (*projectDTO.UpdateInfo, error) {
	return func(ctx context.Context, _ string) (*projectDTO.UpdateInfo, error) {
		if refusal != nil {
			return nil, refusal
		}
		report := preparation.FromContext(ctx)
		out := &projectDTO.UpdateInfo{ServiceUpdates: map[string]projectDTO.ServiceUpdateInfo{}}
		for _, service := range slices.Sorted(func(yield func(string) bool) {
			for key := range rows {
				if !yield(key) {
					return
				}
			}
		}) {
			info := rows[service]
			report.Report(service, dto.PreparationChecking)
			switch {
			case info.Error != "":
				report.Report(service, dto.PreparationFailed)
			case info.HasUpdate:
				report.Report(service, dto.PreparationUpdate)
			default:
				report.Report(service, dto.PreparationCurrent)
			}
			out.ServiceUpdates[service] = projectDTO.ServiceUpdateInfo{UpdateInfo: info}
		}
		return out, nil
	}
}

func preparationRows(t *testing.T, f *lifecycleFixture, revision string, services []string) ([]dto.PreparationService, error) {
	t.Helper()
	store := preparation.NewStore(nil)
	binding := preparation.Binding{Environment: "0", Project: f.project.ID, Actor: "operator"}
	handle := store.Begin(t.Context(), preparationKey, binding, nil)
	_, err := f.service.PrepareImageLifecycle(preparation.WithReporter(t.Context(), handle), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: revision, Services: services})
	handle.Finish()
	got, _ := store.Get(preparationKey, binding)
	require.True(t, got.Available)
	return got.Services, err
}

func TestPreparationAttributesOnlyTheFailingSelectedService(t *testing.T) {
	current := func() *imageDTO.UpdateInfo { return &imageDTO.UpdateInfo{State: "current", CurrentVersion: "1.0.0"} }
	failed := func() *imageDTO.UpdateInfo {
		return &imageDTO.UpdateInfo{State: "error", Error: "registry unavailable"}
	}
	rebuild := func() *imageDTO.UpdateInfo {
		return &imageDTO.UpdateInfo{HasUpdate: true, State: "rebuild", CurrentVersion: "1.0.0", LatestVersion: "1.0.0"}
	}

	t.Run("early failure then success", func(t *testing.T) {
		f, revision := preparationStack(t)
		f.service.SetLifecycleChecker(preparationChecker(map[string]*imageDTO.UpdateInfo{"app": failed(), "db": current(), "side": current()}, nil))
		rows, err := preparationRows(t, f, revision, []string{"app", "db"})
		lifecycleCode(t, err, "update.check-unavailable")
		require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationFailed}, {Name: "db", State: dto.PreparationCurrent}}, rows)
	})
	t.Run("candidate lookup fails after another service", func(t *testing.T) {
		f, revision := preparationStack(t)
		f.service.SetLifecycleChecker(preparationChecker(map[string]*imageDTO.UpdateInfo{"app": rebuild(), "db": rebuild(), "side": current()}, nil))
		rows, err := preparationRows(t, f, revision, []string{"app", "db"})
		require.Error(t, err)
		require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationUpdate}, {Name: "db", State: dto.PreparationFailed}}, rows)
	})
	t.Run("unselected failure is never shown", func(t *testing.T) {
		f, revision := preparationStack(t)
		f.service.SetLifecycleChecker(preparationChecker(map[string]*imageDTO.UpdateInfo{"app": current(), "db": current(), "side": failed()}, nil))
		rows, _ := preparationRows(t, f, revision, []string{"app", "db"})
		require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationCurrent}, {Name: "db", State: dto.PreparationCurrent}}, rows)
	})
	t.Run("global refusals mark no row", func(t *testing.T) {
		f, revision := preparationStack(t)
		f.service.SetLifecycleChecker(preparationChecker(nil, errors.New("registry check unavailable")))
		rows, err := preparationRows(t, f, revision, nil)
		lifecycleCode(t, err, "update.check-unavailable")
		require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationWaiting}, {Name: "db", State: dto.PreparationWaiting}, {Name: "side", State: dto.PreparationWaiting}}, rows, "a whole-stack update seeds every service with an image")

		rows, err = preparationRows(t, f, strings.Repeat("0", 64), []string{"db"})
		lifecycleCode(t, err, "update.target-changed")
		require.Equal(t, []dto.PreparationService{{Name: "db", State: dto.PreparationWaiting}}, rows)
	})
}
