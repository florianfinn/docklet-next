// Source: docklet-next/docs/design/sqlite-database.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original start of the hub and agent actor host on the store of a killed process.

package di

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/italypaleale/francis/actor"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx/fxtest"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
)

type blockingAlarmActor struct {
	started chan string
	release chan struct{}
}

func (a blockingAlarmActor) Alarm(_ context.Context, name string, _ actor.Envelope) error {
	a.started <- name
	<-a.release
	return nil
}

// A killed process leaves a fresh host registration and a leased alarm behind.
// The next start must neither wait for the registration to expire (90 s) nor for
// the alarm lease (180 s).
func TestActorRuntimeStartsAtOnceAfterAKill(t *testing.T) {
	for _, agent := range []bool{false, true} {
		t.Run(map[bool]string{false: "hub", true: "agent"}[agent], func(t *testing.T) {
			dir := t.TempDir()
			start := func(path string) (chan string, *actor.Service) {
				initialize := database.InitializeHub
				if agent {
					initialize = database.Initialize
				}
				db, err := initialize(t.Context(), sqlitestore.URL(path), database.MigrationOptions{})
				require.NoError(t, err)
				t.Cleanup(func() { _ = db.Close() })
				settingsService, err := settings.NewSettingsService(t.Context(), db)
				require.NoError(t, err)
				require.NoError(t, settingsService.SetStringSetting(t.Context(), "instanceId", "test-instance"))
				lifecycle := fxtest.NewLifecycle(t)
				cfg := &config.Config{AgentMode: agent, DatabaseURL: sqlitestore.URL(path), EncryptionKey: strings.Repeat("k", 32), ActorPort: freeActorPort(t)}
				appCtx, cancel := context.WithCancel(t.Context())
				t.Cleanup(cancel)
				runtime, err := provideActorRuntimeInternal(appCtx, cfg, settingsService, lifecycle, func(err error) { t.Errorf("actor host failed: %v", err) })
				require.NoError(t, err)
				started, release := make(chan string, 4), make(chan struct{})
				require.NoError(t, runtime.RegisterActor("blocking", func(string, *actor.Service) actor.Actor { return blockingAlarmActor{started, release} }))
				ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
				defer stop()
				require.NoError(t, lifecycle.Start(ctx))
				t.Cleanup(func() {
					close(release)
					stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(t.Context()), 15*time.Second)
					defer stopCancel()
					require.NoError(t, lifecycle.Stop(stopCtx))
				})
				return started, runtime.Service()
			}

			started, service := start(filepath.Join(dir, "first.db"))
			require.NoError(t, service.SetAlarm(t.Context(), "blocking", "one", "due", actor.AlarmProperties{DueTime: time.Now()}))
			select {
			case <-started:
			case <-time.After(10 * time.Second):
				t.Fatal("the alarm did not run")
			}

			// The image of the store at this moment is what a kill leaves behind.
			killed := filepath.Join(dir, "killed.db")
			pool, err := sqlitestore.Open(t.Context(), sqlitestore.FrancisPath(filepath.Join(dir, "first.db")), false, false)
			require.NoError(t, err)
			_, err = pool.ExecContext(t.Context(), "VACUUM INTO ?", sqlitestore.FrancisPath(killed))
			require.NoError(t, err)
			require.NoError(t, pool.Close())

			restarted, _ := start(killed)
			select {
			case <-restarted:
			case <-time.After(10 * time.Second):
				t.Fatal("the leased alarm did not run again")
			}
		})
	}
}

func freeActorPort(t *testing.T) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(listener.LocalAddr().String())
	require.NoError(t, err)
	require.NoError(t, listener.Close())
	return port
}
