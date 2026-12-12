// Source: docklet-next/issues/841
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original final-scope shared rebuild refusal and mixed-stack preflight regression proofs.

package project

import (
	"context"
	"crypto/rand"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/auth"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	"github.com/florianfinn/docklet-next/types/contract"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

func narrowingSender(t *testing.T, f *lifecycleFixture, isEdge bool) *activity.RuntimeSender {
	t.Helper()
	adapter := activity.NewRuntimeServiceAdapter(f.service, nil)
	receiver, err := activity.NewRuntimeReceiver(f.runtime, adapter)
	require.NoError(t, err)
	token := rand.Text()
	handler, err := activity.NewRuntimeReceiverHTTP(receiver, &auth.AuthService{}, &config.Config{AgentMode: true, AgentToken: token}, time.Minute)
	require.NoError(t, err)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	tunnels := edge.NewTunnelRegistry()
	endpoint := server.URL
	if isEdge {
		tunnels.Register("remote", systemProtectionTunnel(t, handler, token))
		endpoint = "edge://example"
	}
	sender, err := activity.NewRuntimeSender(activity.RuntimeRemoteTarget{EnvironmentID: "remote", Endpoint: endpoint, Token: token, Edge: isEdge, AgentContractVersion: contract.AgentHubVersion}, func(ctx context.Context, _ string, _ *string, _ string, _ string) (context.Context, context.CancelFunc, error) {
		return ctx, func() {}, nil
	}, server.Client(), tunnels)
	require.NoError(t, err)

	return sender
}

// The checked version and rebuild share a tag only in the coupled fixture.
// Preflight must validate its final scope before admitting any tag-moving pull.
func TestScheduledPreflightNarrowing(t *testing.T) {
	for _, transport := range []string{"local", "Direct", "Edge"} {
		for _, shared := range []bool{false, true} {
			t.Run(transport+map[bool]string{false: "/mixed", true: "/shared"}[shared], func(t *testing.T) {
				tc := patternTagCases(t)[3]
				f, oldRef, newRef, source, _ := newPatternTagStack(t, tc)
				source = strings.Replace(source, "    labels:\n      com.getarcaneapp.arcane.updater.strategy: tag\n", "", 1)
				peerRef := newRef
				if shared {
					peerRef = oldRef
				}
				source += "  peer:\n    image: " + peerRef + "\n    labels:\n      com.getarcaneapp.arcane.updater.strategy: digest\n"
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
				f.tags[peerRef] = lifecycleOldID
				f.workloads["peer"] = lifecycleWorkload{ID: strings.Repeat("e", 64), Service: "peer", Project: "example-stack", Reference: peerRef, ImageID: lifecycleOldID, Running: true}
				f.service.SetLifecycleChecker(func(context.Context, string) (*projectDTO.UpdateInfo, error) {
					version := tc.Update
					return &projectDTO.UpdateInfo{ServiceUpdates: map[string]projectDTO.ServiceUpdateInfo{
						"app":  {UpdateInfo: &version},
						"peer": {UpdateInfo: &imageDTO.UpdateInfo{HasUpdate: true, State: "rebuild", Platform: "linux/amd64"}},
					}}, nil
				})
				current := f.establishBaseline()
				var sender *activity.RuntimeSender
				if transport != "local" {
					sender = narrowingSender(t, f, transport == "Edge")
				}
				resolve := func(scheduled bool, services []string) (*dto.LifecycleIntent, error) {
					request := dto.LifecycleRequest{ExpectedRevision: current.SavedRevision, Services: services}
					if sender == nil {
						ctx := t.Context()
						if scheduled {
							ctx = dto.WithObservedExecution(ctx, dto.ObservedExecution{Mode: "scheduled"})
						}
						return f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, request)
					}
					meta, err := sender.Resolve(t.Context(), activityDTO.RuntimeTargetRequest{Scheduled: scheduled, Registration: activityDTO.RuntimeExecutorIdentity{ManagerID: f.binding.ManagerID, RegistrationID: f.binding.RegistrationID, ExecutorGeneration: f.binding.ExecutorGeneration}, Target: activity.RuntimeTarget{Kind: "stack", ID: f.project.ID}, Lifecycle: &request})
					return meta.Lifecycle, err
				}
				if shared {
					_, err := resolve(false, []string{"peer"})
					lifecycleCode(t, err, "update.service-coupled")
				}
				intent, err := resolve(true, nil)
				if shared {
					lifecycleCode(t, err, "update.service-coupled")
					require.Nil(t, intent)
					assertNoServiceAdmission(t, f)
					return
				}
				require.NoError(t, err)
				require.Equal(t, []string{"peer"}, intent.Request.Services)
				require.Len(t, intent.Selections, 1)
				require.Equal(t, "rebuild", intent.Selections[0].Kind)
				expected := intent.Selections[0].ImageID
				f.onPull = func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					for ref, id := range f.tags {
						if id == lifecycleNewID {
							f.tags[ref] = expected
						}
					}
					f.tags[expected] = expected
				}
				serviceScopePolicy(t, f, intent)
				out := f.wait(f.admit(intent))
				require.Equal(t, activityDTO.StatusSuccess, out.Status, "%+v", out.ImageLifecycle)
				require.Equal(t, expected, f.workloads["peer"].ImageID)
				require.Equal(t, lifecycleOldID, f.workloads["app"].ImageID)
				require.Equal(t, oldRef, f.workloads["app"].Reference)
				require.Len(t, out.ImageLifecycle.Applied, 1)
				require.Positive(t, f.pulls)
			})
		}
	}
}
