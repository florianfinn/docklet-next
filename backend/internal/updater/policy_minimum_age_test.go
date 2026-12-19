// Source: docklet-next/issues/680
// Revision: 9590d35e3340294b3d329053d5846656b5791371
// Retrieved: 2026-11-27
// License: Apache-2.0
// Deviations: Original minimum image age implementation.

package updater

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	policy "github.com/florianfinn/docklet-next/backend/internal/updater/children/policies"
	a "github.com/florianfinn/docklet-next/types/activity"
	st "github.com/florianfinn/docklet-next/types/scheduler"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

func TestMinimumAgeGateAndDisabledBypass(t *testing.T) {
	for _, which := range []string{"young", "eligible", "unknown", "mixed", "partial", "invalid", "disabled", "old", "missing-port", "failing-port", "zero-first-seen", "persistence"} {
		t.Run(which, func(t *testing.T) {
			f := newPolicyFixture(t)
			one := f.save(t, "example-stack", "scheduled")
			info := f.check.ServiceUpdates["app"].UpdateInfo
			info.LatestManifest = "sha256:" + strings.Repeat("d", 64)
			days := "2"
			if which == "disabled" {
				days = "0"
			}
			require.NoError(t, f.s.deps.Settings.UpdateSetting(t.Context(), "updateMinimumAgeDays", days))
			if which == "unknown" {
				info.LatestManifest = ""
				// An aged native-digest row makes a fallback to LatestDigest visible as an admission.
				require.NotEmpty(t, info.LatestDigest)
				c := dto.UpdateCandidate{ImageRef: f.check.ServiceUpdates["app"].ImageRef, Platform: info.Platform, Manifest: info.LatestDigest}
				require.NoError(t, f.p.store.ObserveFirstSeen(t.Context(), c, time.Now().UTC().Add(-72*time.Hour)))
			}
			if which == "invalid" {
				info.LatestManifest = "invalid"
			}
			if which == "mixed" || which == "partial" {
				aux := f.check.ServiceUpdates["app"]
				aux.ImageRef = "registry.example.com/aux:1.0.0"
				auxInfo := *aux.UpdateInfo
				auxInfo.LatestManifest = ""
				aux.UpdateInfo = &auxInfo
				f.check.ServiceUpdates["aaa"] = aux
				f.check.ImageCount = 2
			}
			if which == "eligible" || which == "old" || which == "partial" || which == "zero-first-seen" {
				c := dto.UpdateCandidate{ImageRef: f.check.ServiceUpdates["app"].ImageRef, Platform: info.Platform, Manifest: info.LatestManifest}
				require.NoError(t, f.p.store.ObserveFirstSeen(t.Context(), c, time.Now().UTC().Add(-72*time.Hour)))
				if which == "zero-first-seen" {
					require.NoError(t, f.db.Model(&policy.FirstSeen{}).Where("manifest = ?", c.Manifest).Update("first_seen_at", time.Time{}).Error)
				}
			}
			if which == "persistence" {
				require.NoError(t, f.db.Migrator().DropTable(&policy.FirstSeen{}))
			}
			switch which {
			case "old":
				one.EnvironmentID = "example-remote"
				f.p.ports.contractVersion = func(_ context.Context, _ string) (int, error) { return 25, nil }
			case "missing-port":
				one.EnvironmentID = "example-remote"
				f.p.ports.contractVersion = nil
			case "failing-port":
				one.EnvironmentID = "example-remote"
				f.p.ports.contractVersion = func(_ context.Context, _ string) (int, error) { return 0, errors.New("contract read failed") }
			}
			out, uncertain := f.s.runImagePolicyTarget(t.Context(), f.p, one, "window", "auto-update")
			require.False(t, uncertain)
			if which == "eligible" || which == "partial" || which == "disabled" {
				require.Equal(t, st.Succeeded, out.Status)
				require.Equal(t, 1, f.admissions)
				if which != "disabled" {
					require.Equal(t, []dto.ExpectedCandidate{{Service: "app", Manifest: info.LatestManifest}}, f.bindings[0].Expected)
				} else {
					require.Empty(t, f.bindings[0].Expected)
					var n int64
					require.NoError(t, f.db.Model(&policy.FirstSeen{}).Count(&n).Error)
					require.Zero(t, n)
				}
			} else {
				require.Zero(t, f.admissions)
				code := "update.minimum-age"
				status := st.Skipped
				switch which {
				case "young":
					code = "update.minimum-age-young"
				case "unknown", "mixed", "zero-first-seen":
					code = "update.minimum-age-unknown"
				case "old":
					code = "update.minimum-age-agent"
				case "persistence":
					code = "update.persistence-failed"
					status = st.Failed
				case "invalid":
					code = "update.check-unavailable"
					status = st.Failed
				}
				require.Equal(t, code, out.Code)
				require.Equal(t, status, out.Status)
				var saved policy.Policy
				require.NoError(t, f.db.First(&saved, "id = ?", one.ID).Error)
				require.Equal(t, code, saved.ApplyCode)
				if which == "unknown" {
					var n int64
					require.NoError(t, f.db.Model(&policy.FirstSeen{}).Count(&n).Error)
					require.Equal(t, int64(1), n, "unknown age adds no first-seen row")
				}
			}
		})
	}
}

func TestMinimumAgeExecutorMismatchStaysNeutral(t *testing.T) {
	f := newPolicyFixture(t)
	one := f.save(t, "example-stack", "scheduled")
	row := f.check.ServiceUpdates["app"]
	row.UpdateInfo.LatestManifest = "sha256:" + strings.Repeat("d", 64)
	require.NoError(t, f.s.deps.Settings.UpdateSetting(t.Context(), "updateMinimumAgeDays", "2"))
	c := dto.UpdateCandidate{ImageRef: row.ImageRef, Platform: row.UpdateInfo.Platform, Manifest: row.UpdateInfo.LatestManifest}
	require.NoError(t, f.p.store.ObserveFirstSeen(t.Context(), c, time.Now().UTC().Add(-72*time.Hour)))
	f.wait = func(id string) (a.RuntimeSnapshot, error) {
		// The admitted candidate changed before the executor checked its allowlist.
		snapshot := f.receipts[id]
		snapshot.Status = a.StatusFailed
		snapshot.ImageLifecycle = &dto.LifecycleResult{Code: "update.minimum-age", Recovery: &dto.RecoveryResult{Outcome: "not-needed"}}
		f.receipts[id] = snapshot
		return snapshot, nil
	}
	out, uncertain := f.s.executeImagePolicyTarget(t.Context(), f.p, one, "window", "auto-update")
	require.False(t, uncertain)
	require.Equal(t, []dto.ExpectedCandidate{{Service: "app", Manifest: c.Manifest}}, f.bindings[0].Expected)
	require.Equal(t, "update.minimum-age", out.Code)
	require.Equal(t, st.Skipped, out.Status)

	var child policy.Child
	require.NoError(t, f.db.First(&child, "id = ?", out.ActivityID).Error)
	reconciled, uncertain := f.s.reconcileImagePolicyChild(t.Context(), f.p, one.EnvironmentID, one.TargetID, child)
	require.False(t, uncertain)
	require.Equal(t, out, reconciled)
}
