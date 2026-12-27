// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for encrypted Hub archives on backup targets.

package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/sys/crypto"

	sharedbackup "github.com/florianfinn/docklet-next/backend/internal/backup"
	"github.com/florianfinn/docklet-next/backend/internal/backuptarget"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/pkg/scheduler/entityjobs"
	dto "github.com/florianfinn/docklet-next/types/backup"
)

// open decrypts with the documented key only, as a person without Docklet would.
func (f *copyFixture) open(t *testing.T, encrypted []byte) []byte {
	t.Helper()
	key, err := f.service.copyKeys().Get(t.Context())
	require.NoError(t, err)
	identity, err := age.NewScryptIdentity(key)
	require.NoError(t, err)
	reader, err := age.Decrypt(bytes.NewReader(encrypted), identity)
	require.NoError(t, err)
	plain, err := io.ReadAll(reader)
	require.NoError(t, err)
	return plain
}

func TestEncryptedCopySizeIsExact(t *testing.T) {
	f := newCopyFixture(t)
	for _, size := range []int64{0, 1, 64<<10 - 1, 64 << 10, 64<<10 + 1, 3 * 64 << 10} {
		plain := make([]byte, size)
		_, _ = rand.Read(plain)
		encrypt, want, err := f.service.encryptedCopy(t.Context(), size)
		require.NoError(t, err)
		var out bytes.Buffer
		require.NoError(t, encryptArchive(&out, bytes.NewReader(plain), size, encrypt))
		require.EqualValues(t, want, out.Len(), "size %d", size)
		require.Equal(t, plain, f.open(t, out.Bytes()))
	}
	encrypt, _, err := f.service.encryptedCopy(t.Context(), 10)
	require.NoError(t, err)
	require.Error(t, encryptArchive(io.Discard, bytes.NewReader([]byte("short")), 10, encrypt))
	require.Less(t, int64(200)+16*(dto.MaxSystemArchiveBytes>>16+1), int64(maxEncryptionOverhead))
}

func TestCopyIsNeverPlainWithoutAReadableKey(t *testing.T) {
	f := newCopyFixture(t)
	require.NoError(t, f.service.ensureCopyKey(t.Context()))
	require.NoError(t, f.service.db.Model(&sharedbackup.SystemBackupRecoveryConfig{}).Where("1 = 1").Update("encrypted_recovery_key", "written with another encryption key").Error)
	require.EqualError(t, f.service.copyArchive(t.Context(), f.run), "backup.copy.key-unavailable")
	require.Equal(t, "backup.copy.key-unavailable", f.run.CopyErrorCode)
	require.Empty(t, f.members)
}

func TestHubCopyKeyIsSeparateStableAndRemembersItsViewer(t *testing.T) {
	f := newCopyFixture(t)
	volumeKey, err := sharedbackup.GenerateRecoveryKey()
	require.NoError(t, err)
	require.NoError(t, f.service.recoveryKeys.Set(t.Context(), volumeKey))
	f.service.ensureCopyKeyForPolicies(t.Context(), []dto.SystemBackupPolicy{{ID: "local"}})
	status, err := f.service.copyKeyStatus(t.Context())
	require.NoError(t, err)
	require.Equal(t, dto.SystemBackupCopyKey{}, status, "no key without a target")
	f.service.ensureCopyKeyForPolicies(t.Context(), []dto.SystemBackupPolicy{{ID: "local"}, {ID: "copy", TargetID: "archive"}})
	status, err = f.service.copyKeyStatus(t.Context())
	require.NoError(t, err)
	require.Equal(t, dto.SystemBackupCopyKey{Configured: true}, status)
	key, err := f.service.CopyKey(t.Context())
	require.NoError(t, err)
	require.NoError(t, sharedbackup.ValidateRecoveryKey(key))
	require.NotEqual(t, volumeKey, key)
	require.NoError(t, f.service.ensureCopyKey(t.Context()))
	again, err := f.service.CopyKey(t.Context())
	require.NoError(t, err)
	require.Equal(t, key, again, "an existing key is never replaced")
	status, err = f.service.copyKeyStatus(t.Context())
	require.NoError(t, err)
	require.Equal(t, dto.SystemBackupCopyKey{Configured: true, Viewed: true}, status)
	unchanged, err := f.service.recoveryKeys.Get(t.Context())
	require.NoError(t, err)
	require.Equal(t, volumeKey, unchanged)
}

func TestStartupCreatesTheKeyForExistingSchedules(t *testing.T) {
	f := newCopyFixture(t)
	f.service.jobs = entityjobs.New("system-backup:", sharedbackup.SystemAdmissionScope)
	f.service.store.Policies = func(context.Context) ([]dto.SystemBackupPolicy, error) {
		return []dto.SystemBackupPolicy{{ID: "daily", TargetID: f.run.CopyTargetID}}, nil
	}
	f.service.RegisterBackupJobOnStartup(t.Context())
	status, err := f.service.copyKeyStatus(t.Context())
	require.NoError(t, err)
	require.True(t, status.Configured)
}

func TestUploadOpensEncryptedArchives(t *testing.T) {
	f := newCopyFixture(t)
	foreign, err := sharedbackup.GenerateRecoveryKey()
	require.NoError(t, err)
	seal := func(key string, factor int) []byte {
		recipient, err := age.NewScryptRecipient(key)
		require.NoError(t, err)
		recipient.SetWorkFactor(factor)
		var out bytes.Buffer
		w, err := age.Encrypt(&out, recipient)
		require.NoError(t, err)
		_, err = w.Write([]byte("archive"))
		require.NoError(t, err)
		require.NoError(t, w.Close())
		return out.Bytes()
	}
	open := func(body []byte, key string) (string, error) {
		reader, err := f.service.openUpload(t.Context(), bytes.NewReader(body), key)
		if err != nil {
			return "", err
		}
		plain, err := io.ReadAll(reader)
		return string(plain), err
	}
	encrypted := seal(foreign, 10)
	_, err = open(encrypted, "")
	require.ErrorIs(t, err, errArchiveKeyRequired, "a new hub has no key")
	require.NoError(t, f.service.ensureCopyKey(t.Context()))
	own, err := f.service.copyKeys().Get(t.Context())
	require.NoError(t, err)
	for _, tc := range []struct {
		name, key, plain string
		body             []byte
		err              error
		unreadable       bool
	}{
		{name: "plain archive", body: []byte("archive"), plain: "archive"},
		{name: "short plain archive", body: []byte("a"), plain: "a"},
		{name: "own key", body: seal(own, 10), plain: "archive"},
		{name: "own key beside a wrong one", body: seal(own, 10), key: foreign, plain: "archive"},
		{name: "key of another hub missing", body: encrypted, err: errArchiveKeyRequired},
		{name: "key of another hub", body: encrypted, key: foreign, plain: "archive"},
		{name: "wrong key", body: seal(foreign, 10), key: "WRONG", err: errArchiveKeyInvalid},
		{name: "truncated", body: encrypted[:len(encrypted)-3], key: foreign, unreadable: true},
		{name: "damaged header", body: append([]byte(ageIntro), "nonsense"...), key: foreign, err: errInvalidArchive},
		{name: "costly derivation", body: bytes.Replace(encrypted, []byte(" 10\n"), []byte(" 20\n"), 1), key: foreign, err: errInvalidArchive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plain, err := open(tc.body, tc.key)
			if tc.unreadable {
				require.Error(t, err)
				reader, openErr := f.service.openUpload(t.Context(), bytes.NewReader(tc.body), tc.key)
				require.NoError(t, openErr)
				_, _, err = f.service.receiveArchive(t.Context(), "system-1", reader)
				require.ErrorIs(t, err, errInvalidArchive)
				return
			}
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.plain, plain)
		})
	}
	require.Equal(t, "backup.archive_key_required", uploadErrorCode(fmt.Errorf("upload: %w", errArchiveKeyRequired)))
	require.Equal(t, "backup.archive_key_invalid", uploadErrorCode(errArchiveKeyInvalid))
}

func plainCopyFixture(t *testing.T) (*copyFixture, string) {
	t.Helper()
	f := newCopyFixture(t)
	dir := filepath.Join(f.root, "docklet-backups/hub")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	add := func(id string, local, recorded bool) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, id+".tar"), []byte("archive"), 0o600))
		if local {
			require.NoError(t, os.WriteFile(filepath.Join(f.service.backupDir(), id+".tar"), []byte("archive"), 0o600))
		}
		if recorded {
			require.NoError(t, f.service.db.Create(copyRow(&dto.SystemBackupRun{ID: id, ArchiveName: id + ".tar", CopyState: dto.SystemBackupCopySucceeded, CopyFormat: dto.SystemBackupCopyPlain, CopyTargetID: f.run.CopyTargetID})).Error)
		}
	}
	add("earlier", true, true)
	add("orphan", false, false)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "not an archive.tar"), []byte("x"), 0o600))
	return f, dir
}

func TestCopyReplacesRecordedPlainArchivesAndListsTheRest(t *testing.T) {
	f, dir := plainCopyFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "crashed.tar.partial"), []byte("most of it"), 0o600))
	require.NoError(t, f.service.copyArchive(t.Context(), f.run))
	require.FileExists(t, filepath.Join(dir, "earlier.tar"), "the backup itself does not wait for older copies")
	f.service.replacePlainCopies(t.Context(), f.run.CopyTargetID)
	require.NoFileExists(t, filepath.Join(dir, "earlier.tar"))
	copied, err := os.ReadFile(filepath.Join(dir, "earlier.tar.age"))
	require.NoError(t, err)
	require.Equal(t, []byte("archive"), f.open(t, copied))
	var row copyRunRow
	require.NoError(t, f.service.db.First(&row, "id = ?", "earlier").Error)
	require.Equal(t, dto.SystemBackupCopyEncrypted, row.CopyFormat)

	require.FileExists(t, filepath.Join(dir, "orphan.tar"), "nothing is deleted silently")
	found, err := f.service.PlainCopies(t.Context())
	require.NoError(t, err)
	require.Len(t, found, 2)
	require.Equal(t, "orphan", found[0].BackupID)
	require.EqualValues(t, 7, found[0].Size)
	require.False(t, found[0].ModifiedAt.IsZero())
	require.Equal(t, "crashed", found[1].BackupID, "a partial file holds most of the database")
	require.NoError(t, f.service.DeletePlainCopy(t.Context(), f.run.CopyTargetID, "crashed"))
	require.NoFileExists(t, filepath.Join(dir, "crashed.tar.partial"))

	require.ErrorIs(t, f.service.DeletePlainCopy(t.Context(), f.run.CopyTargetID, "saved"), ErrSystemBackupNotFound, "only a listed archive")
	require.ErrorIs(t, f.service.DeletePlainCopy(t.Context(), "other", "orphan"), ErrSystemBackupNotFound)
	require.NoError(t, f.service.DeletePlainCopy(t.Context(), f.run.CopyTargetID, "orphan"))
	require.NoFileExists(t, filepath.Join(dir, "orphan.tar"))
	require.FileExists(t, filepath.Join(dir, "saved.tar.age"))
	found, err = f.service.PlainCopies(t.Context())
	require.NoError(t, err)
	require.Empty(t, found)
}

// The plain archive must stay until its encrypted form is complete, and an interruption repeats both.
func TestInterruptedReplacementKeepsAnArchiveAndIsRepeated(t *testing.T) {
	f, dir := plainCopyFixture(t)
	require.NoError(t, f.service.ensureCopyKey(t.Context()))
	f.fail = "space"
	require.Error(t, f.service.replaceRecordedCopies(t.Context(), f.run.CopyTargetID))
	require.FileExists(t, filepath.Join(dir, "earlier.tar"))
	require.NoFileExists(t, filepath.Join(dir, "earlier.tar.age"))
	f.fail = ""
	require.NoError(t, os.WriteFile(filepath.Join(dir, "earlier.tar.age"), []byte("half"), 0o600))
	require.NoError(t, os.Remove(filepath.Join(dir, "earlier.tar")))
	require.NoError(t, f.service.replaceRecordedCopies(t.Context(), f.run.CopyTargetID))
	copied, err := os.ReadFile(filepath.Join(dir, "earlier.tar.age"))
	require.NoError(t, err)
	require.Equal(t, []byte("archive"), f.open(t, copied))
}

// After a hub restore an older record can say "plain" while the target holds the encrypted form.
func TestRetentionRemovesBothForms(t *testing.T) {
	f, dir := plainCopyFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "earlier.tar.age"), []byte("x"), 0o600))
	run := &dto.SystemBackupRun{ID: "earlier", ArchiveName: "earlier.tar", CopyTargetID: f.run.CopyTargetID, CopyFormat: dto.SystemBackupCopyPlain}
	require.NoError(t, f.service.removeArchiveCopy(t.Context(), run))
	require.NoFileExists(t, filepath.Join(dir, "earlier.tar"))
	require.NoFileExists(t, filepath.Join(dir, "earlier.tar.age"))
	require.FileExists(t, filepath.Join(dir, "orphan.tar"))
}

func TestOneBadArchiveDoesNotStopTheOthers(t *testing.T) {
	f, dir := plainCopyFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.tar"), []byte("archive"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(f.service.backupDir(), "bad.tar"), []byte("arch"), 0o600))
	require.NoError(t, f.service.db.Create(copyRow(&dto.SystemBackupRun{ID: "bad", ArchiveName: "bad.tar", CopyState: dto.SystemBackupCopySucceeded, CopyFormat: dto.SystemBackupCopyPlain, CopyTargetID: f.run.CopyTargetID})).Error)
	require.ErrorContains(t, f.service.replaceRecordedCopies(t.Context(), f.run.CopyTargetID), "bad: ")
	require.NoFileExists(t, filepath.Join(dir, "earlier.tar"))
	require.FileExists(t, filepath.Join(dir, "bad.tar"))
}

// Deleting an archive by hand removes only the local file, also while its copy is being replaced.
func TestReplacementOfADeletedBackupKeepsItsCopy(t *testing.T) {
	f, dir := plainCopyFixture(t)
	rows, err := f.service.plainCopyRuns(t.Context(), f.run.CopyTargetID)
	require.NoError(t, err)
	require.NoError(t, f.service.db.Where("id = ?", "earlier").Delete(&copyRunRow{}).Error)
	require.NoError(t, f.service.replaceCopy(t.Context(), rows[0]))
	require.NoFileExists(t, filepath.Join(dir, "earlier.tar"))
	require.FileExists(t, filepath.Join(dir, "earlier.tar.age"))
}

func TestMaintenanceStopsTheReplacement(t *testing.T) {
	f, dir := plainCopyFixture(t)
	f.copyEntered, f.blockCopy = make(chan context.Context, 1), true
	done := make(chan struct{})
	go func() { defer close(done); f.service.replacePlainCopies(t.Context(), f.run.CopyTargetID) }()
	<-f.copyEntered
	require.NoError(t, f.service.maintenance.Begin("next", "backup"))
	require.NoError(t, f.service.maintenance.Wait(t.Context()))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the drain did not end the replacement")
	}
	require.FileExists(t, filepath.Join(dir, "earlier.tar"))
}

// A new hub with another encryption key restores a copy: the stored key is lost, a person repairs it.
func TestOnlyAPersonReplacesAnUnreadableKey(t *testing.T) {
	f := newCopyFixture(t)
	require.NoError(t, f.service.ensureCopyKey(t.Context()))
	former, err := f.service.CopyKey(t.Context())
	require.NoError(t, err)
	reset := func() {
		crypto.InitEncryption(&crypto.Config{Environment: "test", EncryptionKey: "synthetic-encryption-key-at-least-32-bytes"})
	}
	t.Cleanup(reset)
	crypto.InitEncryption(&crypto.Config{Environment: "test", EncryptionKey: "another-synthetic-encryption-key-32-bytes"})
	f.service.ensureCopyKeyForPolicies(t.Context(), []dto.SystemBackupPolicy{{ID: "daily", TargetID: "nas"}})
	_, _, err = f.service.encryptedCopy(t.Context(), 1)
	require.ErrorIs(t, err, errCopyKey, "startup and the copy never replace a key")

	f.service.targets = backuptarget.NewService(backuptarget.Dependencies{Store: &backuptarget.Store{DB: f.service.db}})
	f.service.store.ReconcilePolicies = func(context.Context, []dto.UpdateSystemBackupPolicy, func(context.Context, *dto.SystemBackupPolicy, dto.UpdateSystemBackupPolicy) error, func(context.Context, string), func(context.Context, *dto.SystemBackupPolicy)) error {
		return nil
	}
	f.service.store.Policies = func(context.Context) ([]dto.SystemBackupPolicy, error) { return nil, nil }
	save := func() dto.SystemBackupCopyKey {
		page, err := f.service.UpdatePolicies(t.Context(), []dto.UpdateSystemBackupPolicy{{Enabled: true, Schedule: "0 0 3 * * *", RetentionCount: 7, TargetID: f.run.CopyTargetID}})
		require.NoError(t, err)
		return page.CopyKey
	}
	require.Equal(t, dto.SystemBackupCopyKey{Configured: true}, save(), "the page asks to open the new key")
	fresh, err := f.service.CopyKey(t.Context())
	require.NoError(t, err)
	require.NotEqual(t, former, fresh)
	_, _, err = f.service.encryptedCopy(t.Context(), 1)
	require.NoError(t, err)
	require.True(t, save().Viewed, "a readable key stays")
}

func TestPolicyWithATargetCreatesTheKeyFirst(t *testing.T) {
	f := newCopyFixture(t)
	f.service.targets = backuptarget.NewService(backuptarget.Dependencies{Store: &backuptarget.Store{DB: f.service.db}})
	configured := false
	f.service.store.ReconcilePolicies = func(ctx context.Context, _ []dto.UpdateSystemBackupPolicy, _ func(context.Context, *dto.SystemBackupPolicy, dto.UpdateSystemBackupPolicy) error, _ func(context.Context, string), _ func(context.Context, *dto.SystemBackupPolicy)) error {
		status, err := f.service.copyKeyStatus(ctx)
		configured = status.Configured
		return errors.Join(err, errors.New("stop here"))
	}
	_, err := f.service.UpdatePolicies(t.Context(), []dto.UpdateSystemBackupPolicy{{Enabled: true, Schedule: "0 0 3 * * *", RetentionCount: 7}})
	require.Error(t, err)
	require.False(t, configured)
	_, err = f.service.UpdatePolicies(t.Context(), []dto.UpdateSystemBackupPolicy{{Enabled: true, Schedule: "0 0 3 * * *", RetentionCount: 7, TargetID: f.run.CopyTargetID}})
	require.Error(t, err)
	require.True(t, configured)
}

func TestOfflineRestoreExplainsAnEncryptedArchive(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "system-1.tar.age"), []byte("x"), 0o600))
	cfg := &config.Config{DatabaseURL: "file:" + filepath.Join(t.TempDir(), "hub.db"), BackupDir: dir}
	require.ErrorContains(t, OfflineRestore(t.Context(), cfg, "system-1"), "age -d -o system-1.tar system-1.tar.age")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "system-1.tar"), []byte("x"), 0o600))
	require.NotContains(t, OfflineRestore(t.Context(), cfg, "system-1").Error(), "age -d")
}
