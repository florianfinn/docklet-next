// Source: docklet-next/issues/886
// Revision: bbdf22379d8e70d3bb5e746f67fd551eb7428b13
// Retrieved: 2026-12-24
// License: Apache-2.0
// Deviations: Original removal proofs for the stored hub credential.

package tailnet_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/internal/tailnet"
	"github.com/florianfinn/docklet-next/backend/internal/tailnet/tailnettest"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	tailnettypes "github.com/florianfinn/docklet-next/types/tailnet"
)

// hookedSettings runs hook before each save; a returned error fails that save.
type hookedSettings struct {
	*memorySettings
	hook atomic.Pointer[func() error]
}

func (h *hookedSettings) UpdateSettingValues(ctx context.Context, updates []libarcane.SettingUpdate) error {
	if hook := h.hook.Load(); hook != nil {
		if err := (*hook)(); err != nil {
			return err
		}
	}
	return h.memorySettings.UpdateSettingValues(ctx, updates)
}

func connectedService(t *testing.T, backend tailnet.SettingsBackend, fleet *tailnettest.Fleet, mutate ...func(*tailnet.ManagerConfig)) *tailnet.Service {
	t.Helper()
	initCrypto(t)
	service := tailnet.NewServiceOver(newManager(t, fleet, mutate...), tailnet.NewStore(backend))
	_, err := service.Update(t.Context(), tailnettypes.SettingsUpdate{Enabled: true, Mode: tailnettypes.ModeOAuth, ClientID: "example-client", ClientSecret: secret})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return connectionState(service.Manager()) == "connected" }, 2*time.Second, 5*time.Millisecond)
	return service
}

func requireRemoved(t *testing.T, service *tailnet.Service) {
	t.Helper()
	read, err := service.Settings(t.Context())
	require.NoError(t, err)
	require.False(t, read.Enabled)
	require.False(t, read.SecretConfigured)
	require.Empty(t, read.Mode)
	require.Empty(t, read.ClientID)
	status := service.Status(t.Context())
	require.False(t, status.Enabled)
	require.Equal(t, "off", status.Connection.State)
	require.Equal(t, "not-configured", status.Provisioning.State)
}

func offlineProvider(c *tailnet.ManagerConfig) {
	c.Provisioner = &tailnet.Provisioner{BaseURL: "http://127.0.0.1:1"}
}

// T1: the real settings database keeps the route off and unconfigured across a hub restart; the node identity stays.
func TestRemovedCredentialStaysRemovedAfterRestart(t *testing.T) {
	db, err := database.InitializeHub(t.Context(), sqlitestore.URL(filepath.Join(t.TempDir(), "hub.db")), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	open := func() *settings.SettingsService {
		s, err := settings.NewSettingsService(t.Context(), db)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, s.Stop(context.WithoutCancel(t.Context()))) })
		return s
	}
	stateDir := filepath.Join(t.TempDir(), "tailscale")
	identity := filepath.Join(stateDir, "example-identity")
	sameState := func(c *tailnet.ManagerConfig) { c.StateDir = stateDir }
	fleet := tailnettest.NewFleet()
	service := connectedService(t, open(), fleet, offlineProvider, sameState)
	require.NoError(t, os.MkdirAll(stateDir, 0o700))
	require.NoError(t, os.WriteFile(identity, []byte("example"), 0o600))

	out, err := service.RemoveCredential(t.Context())
	require.NoError(t, err)
	require.Equal(t, "docklet-hub", out.Hostname)
	require.False(t, out.SecretConfigured)
	requireRemoved(t, service)
	require.True(t, fleet.Nodes()[0].Closed())
	require.FileExists(t, identity, "only Reset deletes the node identity")

	restartedFleet := tailnettest.NewFleet()
	restarted := tailnet.NewServiceOver(newManager(t, restartedFleet, offlineProvider, sameState), tailnet.NewStore(open()))
	restarted.Start(t.Context())
	requireRemoved(t, restarted)
	require.Zero(t, restartedFleet.Created.Load())
}

// T2: a write that already read the old credential cannot bring it back after a removal requested meanwhile.
func TestRemovalIsSerialisedWithUpdateAndReset(t *testing.T) {
	for name, write := range map[string]func(*tailnet.Service) error{
		"update": func(s *tailnet.Service) error {
			_, err := s.Update(context.Background(), tailnettypes.SettingsUpdate{Enabled: true})
			return err
		},
		"reset": func(s *tailnet.Service) error { _, err := s.Reset(context.Background()); return err },
	} {
		t.Run(name, func(t *testing.T) {
			backend := &hookedSettings{memorySettings: &memorySettings{values: map[string]string{}}}
			service := connectedService(t, backend, tailnettest.NewFleet(), offlineProvider)
			entered, release := make(chan struct{}), make(chan struct{})
			var saves atomic.Int32
			hold := func() error {
				if saves.Add(1) == 1 {
					close(entered)
					<-release
				}
				return nil
			}
			backend.hook.Store(&hold)
			wrote, removed := make(chan error, 1), make(chan error, 1)
			go func() { wrote <- write(service) }()
			<-entered
			go func() { _, err := service.RemoveCredential(context.Background()); removed <- err }()
			// The removal must wait for the held write; without serialisation it completes here and is then overwritten.
			var early bool
			var removeErr error
			select {
			case removeErr = <-removed:
				early = true
			case <-time.After(100 * time.Millisecond):
			}
			close(release)
			require.NoError(t, <-wrote)
			if !early {
				removeErr = <-removed
			}
			require.NoError(t, removeErr)
			requireRemoved(t, service)
		})
	}
	t.Run("a later update wins", func(t *testing.T) {
		service := connectedService(t, &memorySettings{values: map[string]string{}}, tailnettest.NewFleet(), offlineProvider)
		_, err := service.RemoveCredential(t.Context())
		require.NoError(t, err)
		out, err := service.Update(t.Context(), tailnettypes.SettingsUpdate{Enabled: true, Mode: tailnettypes.ModeOAuth, ClientID: "example-next", ClientSecret: secret})
		require.NoError(t, err)
		require.True(t, out.SecretConfigured)
		require.Eventually(t, func() bool { return connectionState(service.Manager()) == "connected" }, 2*time.Second, 5*time.Millisecond)
	})
}

// T3: a host key or setup test in flight for the removed credential is discarded.
func TestRemovalDiscardsInFlightProviderResults(t *testing.T) {
	for _, flight := range []string{"mint", "setup test"} {
		t.Run(flight, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/api/v2/oauth/token":
					_, _ = w.Write([]byte(`{"access_token":"test-only"}`))
				case r.Method == http.MethodPost:
					close(entered)
					<-release
					_, _ = w.Write([]byte(jsonKey("k1", tailnettest.Key("auth", "example-host"))))
				}
			}))
			t.Cleanup(provider.Close)
			service := connectedService(t, &memorySettings{values: map[string]string{}}, tailnettest.NewFleet(), func(c *tailnet.ManagerConfig) {
				c.Provisioner = &tailnet.Provisioner{BaseURL: provider.URL}
			})
			manager := service.Manager()
			require.Eventually(t, func() bool { return manager.Status().Provisioning.State == "ok" }, 2*time.Second, 5*time.Millisecond)
			type outcome struct {
				key  string
				test tailnettypes.TestResult
				err  error
			}
			done := make(chan outcome, 1)
			go func() {
				var out outcome
				if flight == "mint" {
					out.key, _, out.err = manager.ProvisionHostKey(context.Background(), "")
				} else {
					out.test, out.err = manager.Test(context.Background())
				}
				done <- out
			}()
			<-entered
			_, err := service.RemoveCredential(t.Context())
			close(release)
			got := <-done
			require.NoError(t, err)
			if flight == "mint" {
				require.Empty(t, got.key)
				var problem *tailnettypes.Problem
				require.ErrorAs(t, got.err, &problem)
				require.Equal(t, tailnettypes.CodeNotConnected, problem.Code)
			} else {
				require.NoError(t, got.err)
				require.True(t, got.test.Stale)
			}
			requireRemoved(t, service)
		})
	}
}

func jsonKey(id, key string) string { return `{"id":"` + id + `","key":"` + key + `"}` }

// T4: a failed save reports the error and changes neither the running node nor the stored credential.
func TestFailedRemovalKeepsTheRunningNode(t *testing.T) {
	backend := &hookedSettings{memorySettings: &memorySettings{values: map[string]string{}}}
	fleet := tailnettest.NewFleet()
	service := connectedService(t, backend, fleet, offlineProvider)
	before := service.Status(t.Context())
	unavailable := errors.New("synthetic settings failure")
	fail := func() error { return unavailable }
	backend.hook.Store(&fail)
	_, err := service.RemoveCredential(t.Context())
	require.ErrorIs(t, err, unavailable)
	after := service.Status(t.Context())
	require.Equal(t, "connected", after.Connection.State)
	require.Equal(t, before.Generation, after.Generation)
	require.Equal(t, before.CredentialRevision, after.CredentialRevision)
	require.False(t, fleet.Nodes()[0].Closed())
	read, err := service.Settings(t.Context())
	require.NoError(t, err)
	require.True(t, read.Enabled)
	require.True(t, read.SecretConfigured)
}

// T5: a value that the current encryption key cannot open can still be removed.
func TestUndecryptableCredentialCanBeRemoved(t *testing.T) {
	initCrypto(t)
	backend := &memorySettings{values: map[string]string{"tailnetEnabled": "true", "tailnetCredential": "not-a-sealed-value"}}
	service := tailnet.NewServiceOver(newManager(t, tailnettest.NewFleet()), tailnet.NewStore(backend))
	_, err := service.Settings(t.Context())
	require.Error(t, err)
	_, err = service.RemoveCredential(t.Context())
	require.NoError(t, err)
	requireRemoved(t, service)
}

// T7: an update without a new secret has nothing left to keep.
func TestEmptyUpdateAfterRemovalStaysUnconfigured(t *testing.T) {
	service := connectedService(t, &memorySettings{values: map[string]string{}}, tailnettest.NewFleet(), offlineProvider)
	_, err := service.RemoveCredential(t.Context())
	require.NoError(t, err)
	out, err := service.Update(t.Context(), tailnettypes.SettingsUpdate{})
	require.NoError(t, err)
	require.False(t, out.SecretConfigured)
	require.Empty(t, out.ClientID)
	requireRemoved(t, service)
	_, err = service.Update(t.Context(), tailnettypes.SettingsUpdate{Enabled: true, Mode: tailnettypes.ModeOAuth})
	require.ErrorIs(t, err, tailnet.ErrInvalidCredential)
}
