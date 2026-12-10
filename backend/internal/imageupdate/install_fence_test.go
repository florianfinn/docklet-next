// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original proof that stack checks observed before a verified install never replace its stamped rows.

package imageupdate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var (
	fenceA = "sha256:" + strings.Repeat("a", 64)
	fenceB = "sha256:" + strings.Repeat("b", 64)
	fenceC = "sha256:" + strings.Repeat("c", 64)
	fenceI = "sha256:" + strings.Repeat("d", 64)
)

// fenceRow is a stack check row of service observing current with candidate latest.
func fenceRow(service, store, current, latest string) ImageUpdateRecord {
	return ImageUpdateRecord{ID: "project::stack::" + service, ProjectID: "stack", ServiceName: service, Repository: "registry.example.com/app", Tag: "stable", CheckTime: time.Now().UTC(), Platform: new("native-v1:" + store + ":linux/amd64"), CurrentDigest: new(current), LatestDigest: new(latest), HasUpdate: current != latest, UpdateType: UpdateTypeDigest}
}

func fenceStored(t *testing.T, db *database.DB, service string) ImageUpdateRecord {
	t.Helper()
	var got ImageUpdateRecord
	require.NoError(t, db.Where("id = ?", "project::stack::"+service).First(&got).Error)
	return got
}

func fenceIDs(rows []ImageUpdateRecord) map[string]bool {
	out := map[string]bool{}
	for _, row := range rows {
		out[row.ServiceName] = row.HasUpdate
	}
	return out
}

func TestSaveProjectChecksKeepsInstalledRowAgainstStaleCheck(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	ctx := t.Context()
	stale := svc.ProjectInstallFence("stack")
	require.NoError(t, db.Create(&[]ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB), fenceRow("other", "classic", fenceA, fenceB)}).Error)
	installed := map[string]InstalledImage{"app": {ImageID: fenceB}}
	require.NoError(t, svc.MarkProjectServicesInstalled(ctx, "stack", installed, installed))

	// The stale check observed A before the install: A→B (row 1) and A→C (row 3).
	got, err := svc.SaveProjectChecks(ctx, "stack", stale, []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceC), fenceRow("other", "classic", fenceA, fenceC)})
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"app": false, "other": true}, fenceIDs(got), "answer carries the stored acknowledgement")
	app := fenceStored(t, db, "app")
	require.False(t, app.HasUpdate)
	require.Equal(t, fenceB, *app.CurrentDigest)
	require.Equal(t, fenceC, *fenceStored(t, db, "other").LatestDigest, "services without a newer stamp save as before")
}

func TestSaveProjectChecksOverlappingChecksKeepNewer(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	ctx := t.Context()
	before := svc.ProjectInstallFence("stack")
	installed := map[string]InstalledImage{"app": {ImageID: fenceB}}
	require.NoError(t, svc.MarkProjectServicesInstalled(ctx, "stack", installed, installed))
	after := svc.ProjectInstallFence("stack")
	newer := fenceRow("app", "classic", fenceB, fenceC)
	_, err := svc.SaveProjectChecks(ctx, "stack", after, []ImageUpdateRecord{newer})
	require.NoError(t, err)
	got, err := svc.SaveProjectChecks(ctx, "stack", before, []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB)})
	require.NoError(t, err)
	stored := fenceStored(t, db, "app")
	require.Equal(t, fenceB, *stored.CurrentDigest)
	require.Equal(t, fenceC, *stored.LatestDigest)
	require.Equal(t, map[string]bool{"app": true}, fenceIDs(got))
}

func TestSaveProjectChecksPerServiceStamps(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	ctx := t.Context()
	c0 := svc.ProjectInstallFence("stack")
	require.NoError(t, svc.MarkProjectServicesInstalled(ctx, "stack", map[string]InstalledImage{"x": {ImageID: fenceB}}, nil))
	c1 := svc.ProjectInstallFence("stack")
	require.NoError(t, svc.MarkProjectServicesInstalled(ctx, "stack", map[string]InstalledImage{"y": {ImageID: fenceB}}, nil))
	require.NoError(t, db.Create(&[]ImageUpdateRecord{fenceRow("x", "classic", fenceB, fenceB), fenceRow("y", "classic", fenceB, fenceB)}).Error)

	// C0 began before both installs: x and y stay fenced although y's stamp is later.
	_, err := svc.SaveProjectChecks(ctx, "stack", c0, []ImageUpdateRecord{fenceRow("x", "classic", fenceA, fenceB), fenceRow("y", "classic", fenceA, fenceB)})
	require.NoError(t, err)
	require.False(t, fenceStored(t, db, "x").HasUpdate)
	require.False(t, fenceStored(t, db, "y").HasUpdate)

	// C1 began after x's install: its x row saves, y stays fenced.
	_, err = svc.SaveProjectChecks(ctx, "stack", c1, []ImageUpdateRecord{fenceRow("x", "classic", fenceA, fenceC), fenceRow("y", "classic", fenceA, fenceC)})
	require.NoError(t, err)
	require.Equal(t, fenceC, *fenceStored(t, db, "x").LatestDigest)
	require.Equal(t, fenceB, *fenceStored(t, db, "y").LatestDigest)
}

func TestSaveProjectChecksKeyRules(t *testing.T) {
	cases := []struct {
		name   string
		stamp  InstalledImage
		row    ImageUpdateRecord
		fenced bool
	}{
		// A version update changes the tag; only the store-native key counts (row 6).
		{"version tag changed, saw installed", InstalledImage{ImageID: fenceB}, func() ImageUpdateRecord { r := fenceRow("app", "classic", fenceB, fenceC); r.Tag = "2.0"; return r }(), false},
		{"version tag changed, saw old", InstalledImage{ImageID: fenceB}, func() ImageUpdateRecord { r := fenceRow("app", "classic", fenceA, fenceB); r.Tag = "1.0"; return r }(), true},
		// containerd keys are the platform manifest digest, never the shared index ID (row 7).
		{"containerd saw installed manifest", InstalledImage{ImageID: fenceI, Digest: fenceB}, fenceRow("app", "containerd", fenceB, fenceC), false},
		{"containerd index ID is not the key", InstalledImage{ImageID: fenceB, Digest: fenceC}, fenceRow("app", "containerd", fenceB, fenceA), true},
		// Rows without a valid observation are fenced (row 8).
		{"error row", InstalledImage{ImageID: fenceB}, ImageUpdateRecord{ID: "project::stack::app", ProjectID: "stack", ServiceName: "app", LastError: new("update.check-unavailable")}, true},
		{"legacy platform", InstalledImage{ImageID: fenceB}, func() ImageUpdateRecord {
			r := fenceRow("app", "classic", fenceB, fenceC)
			r.Platform = new("linux/amd64")
			return r
		}(), true},
		{"empty stamp key", InstalledImage{}, fenceRow("app", "containerd", fenceB, fenceC), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := setupImageUpdateRegistryTestDBInternal(t)
			svc := &ImageUpdateService{db: db}
			stored := fenceRow("app", "classic", fenceB, fenceB)
			stored.Tag = "stored"
			require.NoError(t, db.Create(&stored).Error)
			fence := svc.ProjectInstallFence("stack")
			require.NoError(t, svc.MarkProjectServicesInstalled(t.Context(), "stack", map[string]InstalledImage{"app": tc.stamp}, nil))
			_, err := svc.SaveProjectChecks(t.Context(), "stack", fence, []ImageUpdateRecord{tc.row})
			require.NoError(t, err)
			require.Equal(t, tc.fenced, fenceStored(t, db, "app").Tag == "stored")
		})
	}
}

func TestSaveProjectChecksAfterInstallSavesNormally(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	installed := map[string]InstalledImage{"app": {ImageID: fenceB}}
	require.NoError(t, svc.MarkProjectServicesInstalled(t.Context(), "stack", installed, installed))
	fence := svc.ProjectInstallFence("stack")
	// Equal generations are not newer stamps (row 11); the row is saved although it saw A.
	_, err := svc.SaveProjectChecks(t.Context(), "stack", fence, []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB)})
	require.NoError(t, err)
	require.True(t, fenceStored(t, db, "app").HasUpdate)

	// A fresh service (process restart) carries no stamps (row 18).
	fresh := &ImageUpdateService{db: db}
	_, err = fresh.SaveProjectChecks(t.Context(), "stack", fresh.ProjectInstallFence("stack"), []ImageUpdateRecord{fenceRow("app", "classic", fenceB, fenceC)})
	require.NoError(t, err)
	require.Equal(t, fenceC, *fenceStored(t, db, "app").LatestDigest)
}

func TestSaveProjectChecksRestoreStampKeepsMatchingObservation(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	ctx := t.Context()
	early := svc.ProjectInstallFence("stack")
	require.NoError(t, db.Create(&[]ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB)}).Error)
	installed := map[string]InstalledImage{"app": {ImageID: fenceB}}
	require.NoError(t, svc.MarkProjectServicesInstalled(ctx, "stack", installed, installed))
	// The restore runs A again; it stamps without acknowledging (row 12).
	require.NoError(t, svc.MarkProjectServicesInstalled(ctx, "stack", map[string]InstalledImage{"app": {ImageID: fenceA}}, nil))
	_, err := svc.SaveProjectChecks(ctx, "stack", early, []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB)})
	require.NoError(t, err)
	stored := fenceStored(t, db, "app")
	require.True(t, stored.HasUpdate, "the late check observed the restored image")
	require.Equal(t, fenceA, *stored.CurrentDigest)
}

func TestMarkProjectServicesInstalledStampSurvivesFailedAcknowledgement(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	ctx := t.Context()
	fence := svc.ProjectInstallFence("stack")
	require.NoError(t, db.Create(&[]ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB)}).Error)
	fail := errors.New("ack failed")
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("fence:fail-ack", func(tx *gorm.DB) { _ = tx.AddError(fail) }))
	installed := map[string]InstalledImage{"app": {ImageID: fenceB}}
	require.ErrorIs(t, svc.MarkProjectServicesInstalled(ctx, "stack", installed, installed), fail)
	require.NoError(t, db.Callback().Update().Remove("fence:fail-ack"))

	// The stamp states what runs (row 13): a stale save is fenced, a check of B saves.
	_, err := svc.SaveProjectChecks(ctx, "stack", fence, []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceC)})
	require.NoError(t, err)
	require.Equal(t, fenceB, *fenceStored(t, db, "app").LatestDigest)
	_, err = svc.SaveProjectChecks(ctx, "stack", fence, []ImageUpdateRecord{fenceRow("app", "classic", fenceB, fenceB)})
	require.NoError(t, err)
	require.False(t, fenceStored(t, db, "app").HasUpdate)
}

func TestSaveProjectChecksDecidesUnderProjectLock(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	ctx := t.Context()
	fence := svc.ProjectInstallFence("stack")
	installed := map[string]InstalledImage{"app": {ImageID: fenceB}}
	acked := make(chan error, 1)
	afterInstallFenceCompare = func() {
		go func() { acked <- svc.MarkProjectServicesInstalled(ctx, "stack", installed, installed) }()
		// With the lock held the stamp waits for the save; give it time to try (row 9).
		select {
		case err := <-acked:
			acked <- err
		case <-time.After(200 * time.Millisecond):
		}
	}
	t.Cleanup(func() { afterInstallFenceCompare = nil })
	_, err := svc.SaveProjectChecks(ctx, "stack", fence, []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB)})
	require.NoError(t, err)
	afterInstallFenceCompare = nil
	require.NoError(t, <-acked)
	stored := fenceStored(t, db, "app")
	require.False(t, stored.HasUpdate, "the stamp either fences the save or its acknowledgement clears the saved row")
	require.Equal(t, fenceB, *stored.CurrentDigest)
}

func TestSaveProjectChecksDropsRemovedServices(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	fence := svc.ProjectInstallFence("stack")
	require.NoError(t, db.Create(&[]ImageUpdateRecord{fenceRow("gone", "classic", fenceA, fenceB), fenceRow("app", "classic", fenceA, fenceB)}).Error)
	require.NoError(t, svc.MarkProjectServicesInstalled(t.Context(), "stack", map[string]InstalledImage{"app": {ImageID: fenceB}, "gone": {ImageID: fenceB}}, nil))
	got, err := svc.SaveProjectChecks(t.Context(), "stack", fence, []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB)})
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"app": true}, fenceIDs(got))
	var count int64
	require.NoError(t, db.Model(&ImageUpdateRecord{}).Where("id = ?", "project::stack::gone").Count(&count).Error)
	require.Zero(t, count, "a service no longer in the model leaves the store")

	// The service returns to the model: a check begun after its stamp saves it.
	_, err = svc.SaveProjectChecks(t.Context(), "stack", svc.ProjectInstallFence("stack"), []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB), fenceRow("gone", "classic", fenceA, fenceB)})
	require.NoError(t, err)
	require.True(t, fenceStored(t, db, "gone").HasUpdate)
}

func TestMarkProjectServicesInstalledCancelledAcknowledgementKeepsStamp(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	svc := &ImageUpdateService{db: db}
	fence := svc.ProjectInstallFence("stack")
	require.NoError(t, db.Create(&[]ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceB)}).Error)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	installed := map[string]InstalledImage{"app": {ImageID: fenceB}}
	require.Error(t, svc.MarkProjectServicesInstalled(cancelled, "stack", installed, installed))
	_, err := svc.SaveProjectChecks(t.Context(), "stack", fence, []ImageUpdateRecord{fenceRow("app", "classic", fenceA, fenceC)})
	require.NoError(t, err)
	require.Equal(t, fenceB, *fenceStored(t, db, "app").LatestDigest, "the stamp of a cancelled acknowledgement still fences")
}
