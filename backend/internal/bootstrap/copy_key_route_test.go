// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test that the real application connects the Hub copy key to the audit log.

package bootstrap

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"

	"github.com/florianfinn/docklet-next/backend/internal/auth"
	"github.com/florianfinn/docklet-next/backend/internal/backup"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/di"
	"github.com/florianfinn/docklet-next/backend/internal/testfixtures"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	authtypes "github.com/florianfinn/docklet-next/types/auth"
)

func TestApplicationShowsAndRecordsTheHubCopyKey(t *testing.T) {
	cfg := &config.Config{DatabaseURL: sqlitestore.URL(filepath.Join(t.TempDir(), "hub.db")), Environment: config.AppEnvironmentTest, AuthMode: "local", JWTRefreshExpiry: time.Hour, AppUrl: "http://127.0.0.1",
		Listen: "127.0.0.1", Port: "0", DockerHost: "unix:///nonexistent-docker.sock", ProjectsDirectory: t.TempDir(), EncryptionKey: "test-only-encryption-key-32-chars"}
	db, err := initializeDBAndMigrateInternal(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	appCtx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	var server *http.Server
	var keys *backup.RecoveryKeyStore
	var users *user.UserService
	var signIn *auth.AuthService
	app := fx.New(applicationOptions(appCtx, cfg, db, cancel, di.AppFailure(func(error) { cancel() })), fx.Populate(&server, &keys, &users, &signIn))
	require.NoError(t, app.Err())
	startCtx, stopStart := context.WithTimeout(t.Context(), 30*time.Second)
	defer stopStart()
	require.NoError(t, app.Start(startCtx))
	t.Cleanup(func() {
		ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		require.NoError(t, app.Stop(ctx))
	})
	testfixtures.ClaimedAdministrator(t, db.DB, users, "admin", "synthetic-Passw0rd-example")
	key, err := backup.GenerateRecoveryKey()
	require.NoError(t, err)
	require.NoError(t, keys.ForHubCopies().Set(t.Context(), key))
	require.NoError(t, signIn.InitializeSignIn(t.Context()), "the claim ends the setup")
	_, tokens, err := signIn.Login(t.Context(), "admin", "synthetic-Passw0rd-example", authtypes.SessionMeta{UserAgent: "test"})
	require.NoError(t, err)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+server.Addr+"/api/backups/copy-key", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode, string(body))
	require.Contains(t, string(body), key)
	var events int64
	require.NoError(t, db.Table("events").Where("type = 'volume.backup.target.key_viewed'").Count(&events).Error)
	require.EqualValues(t, 1, events)
}
