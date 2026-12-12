// Source: docklet-next/issues/841
// Revision: 7630d0acee9ed5e093fbcc9ee3ee8e81fcaa0b44
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 mixed automatic policy outcome coverage.

package updater

import (
	"strings"
	"testing"

	a "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	st "github.com/florianfinn/docklet-next/types/scheduler"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

// A mixed stack applies the rebuild; the executor leaves the unlabelled version
// step (K-1). The job target must keep it available and name the label rule.
func TestMixedAutomaticRunKeepsPendingVersionVisible(t *testing.T) {
	for _, applied := range [][]string{{"rebuild"}, {"app", "rebuild"}, nil} {
		t.Run(strings.Join(applied, "+"), func(t *testing.T) {
			f := newPolicyFixture(t)
			one := f.save(t, "example-stack", "scheduled")
			f.check.ServiceUpdates["rebuild"] = projectDTO.ServiceUpdateInfo{ImageRef: "registry.example.com/rebuild:1.0.0", UpdateInfo: &imageDTO.UpdateInfo{HasUpdate: true, State: "rebuild", LatestDigest: "sha256:" + strings.Repeat("e", 64), Platform: "linux/amd64"}}
			f.check.ImageCount = 2
			f.afterAdmission = func(b dto.PolicyBinding) {
				result := &dto.LifecycleResult{Verified: true}
				for _, service := range applied {
					result.Applied = append(result.Applied, dto.AppliedCandidate{Service: service, Repository: "registry.example.com/" + service, Platform: "linux/amd64", Manifest: "sha256:" + strings.Repeat("f", 64)})
				}
				f.receipts[b.ChildID] = a.RuntimeSnapshot{Activity: a.Activity{Status: a.StatusSuccess, ImageLifecycle: result}, RuntimeKnowledge: a.RuntimeKnowledge{OutcomeState: a.RuntimeOutcomeKnown}}
			}
			out, unknown := f.s.executeImagePolicyTarget(t.Context(), f.p, one, "window", "auto-update")
			require.False(t, unknown)
			require.Equal(t, st.Succeeded, out.Status)
			pending := len(applied) == 1
			require.Equal(t, pending, out.UpdateAvailable)
			if pending {
				require.Equal(t, "update.auto-excluded", out.Code)
			} else {
				require.Empty(t, out.Code)
			}
		})
	}
}
