// Source: docklet-next/docs/design/images-updates.md
// Revision: 8a0cee3e7059c6fa3fd5981ace68a7380a5e107b
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original proof that a stack check observing a replaced image never overwrites the stored check.

package updater

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/stretchr/testify/require"
)

var (
	saveImageA = "sha256:" + strings.Repeat("a", 64)
	saveImageB = "sha256:" + strings.Repeat("b", 64)
	saveImageC = "sha256:" + strings.Repeat("c", 64)
)

const saveAppRef = "registry.example.com/app:1.0.0"

// saveNativeRecord is a native app check observing current → latest.
func saveNativeRecord(at time.Time, current, latest string) imageupdate.ImageUpdateRecord {
	return imageupdate.ImageUpdateRecord{ID: "project::stack::app", ProjectID: "stack", ServiceName: "app", Repository: "registry.example.com/app", Tag: "1.0.0", CheckTime: at, Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: &current, LatestDigest: &latest, HasUpdate: current != latest, UpdateType: imageupdate.UpdateTypeDigest}
}

// saveResolver answers the app reference's local key and counts its reads.
func saveResolver(t *testing.T, key string, err error) (func(ref, platform string) (string, error), *int) {
	calls := new(int)
	return func(ref, platform string) (string, error) {
		*calls++
		require.Equal(t, saveAppRef, ref)
		require.Equal(t, "linux/amd64", platform)
		return key, err
	}, calls
}

func saveStackApp(t *testing.T, records []imageupdate.ImageUpdateRecord, key string, resolveErr error, stored ...imageupdate.ImageUpdateRecord) (imageupdate.ImageUpdateRecord, []imageupdate.ImageUpdateRecord) {
	t.Helper()
	db := setupProjectTestDBInternal(t)
	if len(stored) > 0 {
		require.NoError(t, db.Create(&stored).Error)
	}
	resolve, _ := saveResolver(t, key, resolveErr)
	effective, err := saveProjectUpdateRecordsInternal(db.DB, "stack", records, map[string]string{"app": saveAppRef}, resolve)
	require.NoError(t, err)
	var got imageupdate.ImageUpdateRecord
	require.NoError(t, db.First(&got, "id = ?", "project::stack::app").Error)
	return got, effective
}

var saveStart = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

// Check Y (B→C) and the older stale check X (A→B) both overlap the
// acknowledgement; whatever their start times, only Y's observation survives.
func TestSaveProjectUpdateRecordsOverlappingChecks(t *testing.T) {
	db := setupProjectTestDBInternal(t)
	require.NoError(t, db.Create(new(saveNativeRecord(saveStart.Add(2*time.Minute), saveImageB, saveImageB))).Error)
	resolve, _ := saveResolver(t, saveImageB, nil)
	refs := map[string]string{"app": saveAppRef}
	_, err := saveProjectUpdateRecordsInternal(db.DB, "stack", []imageupdate.ImageUpdateRecord{saveNativeRecord(saveStart, saveImageB, saveImageC)}, refs, resolve)
	require.NoError(t, err)
	_, err = saveProjectUpdateRecordsInternal(db.DB, "stack", []imageupdate.ImageUpdateRecord{saveNativeRecord(saveStart.Add(time.Minute), saveImageA, saveImageB)}, refs, resolve)
	require.NoError(t, err)
	var got imageupdate.ImageUpdateRecord
	require.NoError(t, db.First(&got, "id = ?", "project::stack::app").Error)
	require.True(t, got.HasUpdate)
	require.Equal(t, saveImageB, *got.CurrentDigest)
	require.Equal(t, saveImageC, *got.LatestDigest)
}

// A check that observed the replaced image keeps the acknowledgement; rows of
// removed services are deleted and other projects stay untouched.
func TestSaveProjectUpdateRecordsKeepsRowForReplacedImage(t *testing.T) {
	db := setupProjectTestDBInternal(t)
	acknowledged := saveNativeRecord(saveStart, saveImageB, saveImageB)
	require.NoError(t, db.Create(&[]imageupdate.ImageUpdateRecord{
		acknowledged,
		{ID: "project::stack::gone", ProjectID: "stack", ServiceName: "gone", Repository: "registry.example.com/gone", Tag: "1", CheckTime: saveStart},
		{ID: "project::other::app", ProjectID: "other", ServiceName: "app", Repository: "registry.example.com/app", Tag: "1.0.0", CheckTime: saveStart, HasUpdate: true},
	}).Error)
	resolve, _ := saveResolver(t, saveImageB, nil)
	effective, err := saveProjectUpdateRecordsInternal(db.DB, "stack", []imageupdate.ImageUpdateRecord{saveNativeRecord(saveStart.Add(time.Minute), saveImageA, saveImageB)}, map[string]string{"app": saveAppRef}, resolve)
	require.NoError(t, err)
	require.Len(t, effective, 1)
	require.False(t, effective[0].HasUpdate)
	var rows []imageupdate.ImageUpdateRecord
	require.NoError(t, db.Order("id").Find(&rows).Error)
	require.Len(t, rows, 2, "the removed service's row is deleted")
	require.True(t, rows[0].HasUpdate, "other projects are untouched")
	require.False(t, rows[1].HasUpdate, "the acknowledgement is kept")
	require.Equal(t, saveImageB, *rows[1].CurrentDigest)
}

func TestSaveProjectUpdateRecordsSavesCheckOfCurrentImage(t *testing.T) {
	got, _ := saveStackApp(t, []imageupdate.ImageUpdateRecord{saveNativeRecord(saveStart, saveImageB, saveImageC)}, saveImageB, nil, saveNativeRecord(saveStart.Add(time.Minute), saveImageB, saveImageB))
	require.True(t, got.HasUpdate)
	require.Equal(t, saveImageC, *got.LatestDigest)
}

func TestSaveProjectUpdateRecordsSavesStaleCheckWithoutStoredRow(t *testing.T) {
	got, _ := saveStackApp(t, []imageupdate.ImageUpdateRecord{saveNativeRecord(saveStart, saveImageA, saveImageB)}, saveImageB, nil)
	require.True(t, got.HasUpdate)
	require.Equal(t, saveImageA, *got.CurrentDigest)
}

func TestSaveProjectUpdateRecordsSavesUnidentifiedCheck(t *testing.T) {
	failed := saveNativeRecord(saveStart, saveImageA, saveImageB)
	failed.Platform, failed.LastError, failed.HasUpdate = nil, new("update.check-unavailable"), false
	got, _ := saveStackApp(t, []imageupdate.ImageUpdateRecord{failed}, "", errors.New("must not resolve"), saveNativeRecord(saveStart.Add(time.Minute), saveImageB, saveImageB))
	require.NotNil(t, got.LastError)
}

func TestSaveProjectUpdateRecordsKeepsRowWhenResolutionFails(t *testing.T) {
	got, _ := saveStackApp(t, []imageupdate.ImageUpdateRecord{saveNativeRecord(saveStart, saveImageB, saveImageC)}, "", errors.New("daemon unavailable"), saveNativeRecord(saveStart.Add(-time.Minute), saveImageB, saveImageB))
	require.False(t, got.HasUpdate)
	require.Equal(t, saveImageB, *got.LatestDigest)
}

// One local resolution serves every record of the same reference and platform.
func TestSaveProjectUpdateRecordsResolvesEachReferenceOnce(t *testing.T) {
	db := setupProjectTestDBInternal(t)
	worker := saveNativeRecord(saveStart, saveImageB, saveImageC)
	worker.ID, worker.ServiceName = "project::stack::worker", "worker"
	require.NoError(t, db.Create(&[]imageupdate.ImageUpdateRecord{saveNativeRecord(saveStart, saveImageB, saveImageB), func() imageupdate.ImageUpdateRecord { r := worker; r.CheckTime = saveStart.Add(-time.Hour); return r }()}).Error)
	resolve, calls := saveResolver(t, saveImageB, nil)
	_, err := saveProjectUpdateRecordsInternal(db.DB, "stack", []imageupdate.ImageUpdateRecord{saveNativeRecord(saveStart, saveImageB, saveImageC), worker}, map[string]string{"app": saveAppRef, "worker": saveAppRef}, resolve)
	require.NoError(t, err)
	require.Equal(t, 1, *calls)
}
