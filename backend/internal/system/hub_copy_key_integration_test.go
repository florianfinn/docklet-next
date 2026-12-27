// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original HTTP tests for the key of encrypted Hub archives.

package system

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"filippo.io/age"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/sys/crypto"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	sharedbackup "github.com/florianfinn/docklet-next/backend/internal/backup"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	backupservice "github.com/florianfinn/docklet-next/backend/internal/system/children/backup"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	backuptypes "github.com/florianfinn/docklet-next/types/backup"
	usertypes "github.com/florianfinn/docklet-next/types/user"
)

func TestHubCopyKeyAndEncryptedUploadOverHTTP(t *testing.T) {
	crypto.InitEncryption(&crypto.Config{Environment: "test", EncryptionKey: "synthetic-encryption-key-at-least-32-bytes"})
	db, dsn := newMigratedHubBackupDBWithURL(t)
	system := &SystemService{db: db}
	activities := activity.NewActivityService(db, nil)
	keys := sharedbackup.NewRecoveryKeyStore(db)
	service := backupservice.NewService(backupservice.Dependencies{
		Store: system.backupStoreInternal(), DB: db, Activity: activities, RecoveryKeys: keys,
		Config: &config.Config{DatabaseURL: dsn, BackupDir: t.TempDir()},
	})
	service.SetEvents(event.NewEventService(db, nil, nil))
	router := echo.New()
	api := humaecho.NewWithGroup(router, router.Group("/api"), huma.DefaultConfig("test", "1.0.0"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		work := context.WithValue(ctx.Context(), middleware.ContextKeyUserPermissions, authz.SudoPermissionSet())
		next(huma.WithContext(ctx, context.WithValue(work, usertypes.CurrentUserContextKey{}, &user.User{Username: "admin"})))
	})
	backupservice.RegisterRoutes(api, backupservice.NewHandler(service, activities, t.Context()))
	call := func(method, path string, body []byte, key string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, "/api"+path, bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/octet-stream")
		if key != "" {
			request.Header.Set("X-Docklet-Archive-Key", key)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}

	require.Equal(t, http.StatusNotFound, call(http.MethodGet, "/backups/copy-key", nil, "").Code)
	own, err := sharedbackup.GenerateRecoveryKey()
	require.NoError(t, err)
	require.NoError(t, keys.ForHubCopies().Set(t.Context(), own))
	policies := func() backuptypes.SystemBackupPolicyCollection {
		response := call(http.MethodGet, "/backups/policies", nil, "")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.NotContains(t, response.Body.String(), own)
		var result backuptypes.SystemBackupPolicyCollection
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		require.NotNil(t, result.PlainCopies)
		return result
	}
	require.Equal(t, backuptypes.SystemBackupCopyKey{Configured: true}, policies().CopyKey)
	shown := call(http.MethodGet, "/backups/copy-key", nil, "")
	require.Equal(t, http.StatusOK, shown.Code)
	require.Equal(t, "no-store", shown.Header().Get("Cache-Control"))
	require.Contains(t, shown.Body.String(), own)
	require.True(t, policies().CopyKey.Viewed)
	var events int64
	require.NoError(t, db.Table("events").Where("type = 'volume.backup.target.key_viewed' AND username = 'admin'").Count(&events).Error)
	require.EqualValues(t, 2, events, "every request for the key is recorded")

	run, err := service.CreateBackup(t.Context(), usertypes.SystemUser, backuptypes.SystemBackupTriggerManual, backuptypes.CreateSystemBackupRequest{})
	require.NoError(t, err)
	reader, _, _, err := service.OpenArchive(t.Context(), run.ID)
	require.NoError(t, err)
	archive, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	foreign, err := sharedbackup.GenerateRecoveryKey()
	require.NoError(t, err)
	recipient, err := age.NewScryptRecipient(foreign)
	require.NoError(t, err)
	recipient.SetWorkFactor(10)
	var sealed bytes.Buffer
	writer, err := age.Encrypt(&sealed, recipient)
	require.NoError(t, err)
	_, err = writer.Write(archive)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	refused := call(http.MethodPost, "/backups/upload", sealed.Bytes(), "")
	require.Equal(t, http.StatusUnprocessableEntity, refused.Code)
	require.Contains(t, refused.Body.String(), "backup.archive_key_required")
	refused = call(http.MethodPost, "/backups/upload", sealed.Bytes(), own)
	require.Contains(t, refused.Body.String(), "backup.archive_key_invalid")
	var uploads int64
	require.NoError(t, db.Table("system_backup_runs").Where("trigger = 'uploaded'").Count(&uploads).Error)
	require.Zero(t, uploads, "asking for a key leaves no failed upload")
	accepted := call(http.MethodPost, "/backups/upload", sealed.Bytes(), foreign)
	require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())
	var stored backuptypes.SystemBackupOperation
	require.NoError(t, json.Unmarshal(accepted.Body.Bytes(), &stored))
	reader, size, _, err := service.OpenArchive(t.Context(), stored.BackupID)
	require.NoError(t, err)
	defer func() { _ = reader.Close() }()
	local, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.Equal(t, archive, local, "the local archive is the plain one")
	require.EqualValues(t, len(archive), size)
}

func TestHubBackupRowKeepsTheCopyFormat(t *testing.T) {
	db, _ := newMigratedHubBackupDBWithURL(t)
	store := (&SystemService{db: db}).backupStoreInternal()
	run := &backuptypes.SystemBackupRun{ID: "system-1", Status: backuptypes.SystemBackupStatusSucceeded, Trigger: backuptypes.SystemBackupTriggerManual, CopyState: backuptypes.SystemBackupCopySucceeded, CopyFormat: backuptypes.SystemBackupCopyEncrypted}
	require.NoError(t, store.CreateRun(t.Context(), run))
	stored, err := store.Run(t.Context(), "system-1")
	require.NoError(t, err)
	require.Equal(t, backuptypes.SystemBackupCopyEncrypted, stored.CopyFormat)
	require.NoError(t, db.Exec("INSERT INTO system_backup_runs(id,status,trigger) VALUES('system-0','succeeded','manual')").Error)
	stored, err = store.Run(t.Context(), "system-0")
	require.NoError(t, err)
	require.Equal(t, backuptypes.SystemBackupCopyPlain, stored.CopyFormat, "rows of earlier versions are plain")
}
