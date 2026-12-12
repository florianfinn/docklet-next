// Source: docklet-next/issues/841
// Revision: 7630d0acee9ed5e093fbcc9ee3ee8e81fcaa0b44
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 mixed automatic policy outcome coverage.

package updater

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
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
			f.p.ports.eligibility = func(context.Context, string, string) (dto.UpdateEligibility, error) {
				return dto.UpdateEligibility{Services: []dto.ServiceEligibility{{Service: "app", PolicySource: "default"}}}, nil
			}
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

// An unlabelled container's version step is never admitted to an automatic run
// (K-1): no runtime child, no failure notice; the update stays available.
func TestUnlabelledContainerVersionStepIsNotAdmitted(t *testing.T) {
	for _, tc := range []struct {
		name            string
		state           string
		explicit, admit bool
	}{{"unlabelled version", "version", false, false}, {"labelled version", "version", true, true}, {"unlabelled rebuild", "rebuild", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPolicyFixture(t)
			one, err := f.p.store.Policy(t.Context(), "0", "example-registration", "app", "container")
			require.NoError(t, err)
			one.Mode, one.ActorID, one.TargetIdentity = "scheduled", "example-actor", "app"
			one.SetWindow(&dto.UpdateWindow{Kind: "daily", Time: "04:00"})
			require.NoError(t, f.p.store.SavePolicy(t.Context(), one, 0))
			one.Revision = 1
			f.check.ServiceUpdates["app"].UpdateInfo.State = tc.state
			f.p.ports.targets = func(context.Context, string) ([]updateTarget, error) {
				return []updateTarget{{Kind: "container", ID: "app", Name: "app", ContainerID: "docker-id", Eligible: true, ExplicitPolicy: tc.explicit}}, nil
			}
			f.p.ports.checkContainer = func(context.Context, string, updateTarget) (*projectDTO.UpdateInfo, error) { return f.check, nil }
			admitted := 0
			f.p.ports.admitContainer = func(context.Context, string, string, string, dto.PolicyBinding) (activity.RuntimeAdmissionResult, error) {
				admitted++
				return activity.RuntimeAdmissionResult{}, errors.New("synthetic stop after admission")
			}
			out, _ := f.s.executeImagePolicyTarget(t.Context(), f.p, one, "window", "auto-update")
			require.Equal(t, tc.admit, admitted == 1)
			if !tc.admit {
				require.Equal(t, st.Skipped, out.Status)
				require.Equal(t, "update.auto-excluded", out.Code)
				require.True(t, out.UpdateAvailable)
			}
		})
	}
}

func TestPendingVersionRequiresDefaultPolicyEvidence(t *testing.T) {
	for _, source := range []string{"label", "default", ""} {
		t.Run(source, func(t *testing.T) {
			check := &projectDTO.UpdateInfo{ServiceUpdates: map[string]projectDTO.ServiceUpdateInfo{"app": {UpdateInfo: &imageDTO.UpdateInfo{State: "version"}}}}
			snapshot := a.RuntimeSnapshot{Activity: a.Activity{ImageLifecycle: &dto.LifecycleResult{Applied: []dto.AppliedCandidate{{Service: "rebuild"}}}}}
			eligibility := dto.UpdateEligibility{Services: []dto.ServiceEligibility{{Service: "app", PolicySource: source}}}
			out := pendingVersionTarget(st.TargetOutcome{Status: st.Succeeded}, check, []dto.UpdateCandidate{{Service: "app"}}, dto.PolicyBinding{}, snapshot, eligibility)
			require.Equal(t, source == "default", out.Code == "update.auto-excluded")
		})
	}
}
