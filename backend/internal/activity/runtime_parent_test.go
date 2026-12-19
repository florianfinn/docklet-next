// Source: docklet-next/issues/533
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 proofs for confirmable unparented container actions on the real resolver, executor and Direct/Edge transport.

package activity_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const unreadableCompose = "services: [\n"

func parentRefusal(t *testing.T, err error) *imageDTO.RuntimeParentWarning {
	t.Helper()
	var problem *imageDTO.OperationError
	require.ErrorAs(t, err, &problem)
	require.Equal(t, "runtime.parent-unresolved", problem.Problem.Code)
	require.Equal(t, 409, problem.Status)
	require.NotNil(t, problem.Problem.Parent)
	return problem.Problem.Parent
}

func parentStart(f *runtimeServicesFixture, digest string) activity.RuntimeCommand {
	command := f.command(activity.RuntimeStartContainer, activity.RuntimeTarget{Kind: "container", ID: runtimeContainerID})
	command.Options.AcknowledgedUncertainty = digest
	return command
}

// B3.1: reasons follow the stack rows; a duplicate owner and an empty label stay hard.
func TestRuntimeParentResolverReasons(t *testing.T) {
	t.Run("external", func(t *testing.T) {
		f := newRuntimeServicesFixture(t)
		f.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
		warning := parentRefusal(t, admitErr(f, parentStart(f, "")))
		require.Equal(t, imageDTO.RuntimeParentExternal, warning.Reason)
		require.Equal(t, "ext", warning.Project)
		require.Zero(t, warning.Count)
		require.Empty(t, warning.Peers)
		require.Equal(t, imageDTO.NewRuntimeParentWarning(runtimeContainerID, "ext", nil).Digest, warning.Digest)
	})
	t.Run("owner-unreadable", func(t *testing.T) {
		f := newRuntimeServicesFixture(t)
		f.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
		f.project("example-peer", "example-peer", unreadableCompose)
		f.project("example-readable", "example-readable", "services:\n  app:\n    image: registry.example.com/app:1\n")
		warning := parentRefusal(t, admitErr(f, parentStart(f, "")))
		require.Equal(t, imageDTO.RuntimeParentUnreadable, warning.Reason)
		require.Equal(t, 1, warning.Count)
		require.Equal(t, []imageDTO.RuntimeIdentityPeer{{PeerID: "example-peer", Name: "example-peer", Reason: "compose.identity-unreadable"}}, warning.Peers)
	})
	t.Run("duplicate", func(t *testing.T) {
		f := newRuntimeServicesFixture(t)
		f.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
		f.project("example-one", "example-one", "name: ext\nservices:\n  app:\n    image: registry.example.com/app:1\n")
		f.project("example-two", "example-two", "name: ext\nservices:\n  app:\n    image: registry.example.com/app:1\n")
		err := admitErr(f, parentStart(f, ""))
		var problem *imageDTO.OperationError
		require.ErrorAs(t, err, &problem)
		require.Equal(t, "runtime.target-unavailable", problem.Problem.Code)
		require.Nil(t, problem.Problem.Parent)
		require.Equal(t, "compose.duplicate", problem.Problem.Blocker.Reason)
	})
	t.Run("empty-label", func(t *testing.T) {
		f := newRuntimeServicesFixture(t)
		f.http.setLabels(map[string]string{"com.docker.compose.project": ""})
		f.project("example-peer", "example-peer", unreadableCompose)
		err := admitErr(f, parentStart(f, ""))
		var target *activity.RuntimeTargetError
		require.ErrorAs(t, err, &target)
		require.Equal(t, "runtime.parent-unresolved", target.Code)
	})
	t.Run("acknowledged", func(t *testing.T) {
		f := newRuntimeServicesFixture(t)
		f.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
		warning := parentRefusal(t, admitErr(f, parentStart(f, "")))
		runID := f.run(parentStart(f, warning.Digest))
		require.Len(t, runtimeEffectEvents(f.http.snapshot()), 1)
		var count int64
		require.NoError(t, f.db.Table("activity_messages").Where("activity_id = ? AND code = ?", runID, "runtime.parent-acknowledged").Count(&count).Error)
		require.EqualValues(t, 1, count)
	})
}

func admitErr(f *runtimeServicesFixture, command activity.RuntimeCommand) error {
	result, err := f.runtime.Admit(f.t.Context(), command)
	if err == nil {
		f.t.Fatalf("admitted %s", result.ActivityID)
	}
	return err
}

// B3.2: a digest of another container, label or unreadable set never admits; the answer is the fresh warning.
func TestRuntimeParentDigestIdentity(t *testing.T) {
	f := newRuntimeServicesFixture(t)
	f.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
	f.project("example-peer", "example-peer", unreadableCompose)
	fresh := parentRefusal(t, admitErr(f, parentStart(f, "")))
	peer := []imageDTO.RuntimeIdentityPeer{{PeerID: "example-peer", Name: "example-peer", Reason: "compose.identity-unreadable"}}
	other := runtimeContainerID[:63] + "0"
	for name, digest := range map[string]string{
		"container": imageDTO.NewRuntimeParentWarning(other, "ext", peer).Digest,
		"label":     imageDTO.NewRuntimeParentWarning(runtimeContainerID, "other", peer).Digest,
		"peers":     imageDTO.NewRuntimeParentWarning(runtimeContainerID, "ext", nil).Digest,
		"reason":    imageDTO.NewRuntimeParentWarning(runtimeContainerID, "ext", []imageDTO.RuntimeIdentityPeer{{PeerID: "example-peer", Name: "example-peer", Reason: "compose.env-file-missing"}}).Digest,
	} {
		require.NotEqual(t, fresh.Digest, digest, name)
		require.Equal(t, *fresh, *parentRefusal(t, admitErr(f, parentStart(f, digest))), name)
	}
	require.Empty(t, runtimeEffectEvents(f.http.snapshot()))
}

// B3.11: a confirmation is bound to the rows it saw; changed rows refuse with a fresh
// warning, and a parent that now resolves admits normally.
func TestRuntimeParentStaleConfirmation(t *testing.T) {
	f := newRuntimeServicesFixture(t)
	f.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
	path := f.project("example-peer", "example-peer", unreadableCompose)
	old := parentRefusal(t, admitErr(f, parentStart(f, "")))
	require.Equal(t, imageDTO.RuntimeParentUnreadable, old.Reason)

	require.NoError(t, os.WriteFile(filepath.Join(path, "compose.yaml"), []byte("name: other\nservices:\n  app:\n    image: registry.example.com/app:1\n"), 0644))
	cleared := parentRefusal(t, admitErr(f, parentStart(f, old.Digest)))
	require.Equal(t, imageDTO.RuntimeParentExternal, cleared.Reason)
	require.NotEqual(t, old.Digest, cleared.Digest)
	require.Empty(t, runtimeEffectEvents(f.http.snapshot()))

	// A parent that now resolves admits normally through the HTTP service, which
	// re-resolves the target first (TestRuntimeParentHTTPAdmission); a caller still
	// naming the unparented target sees a changed target.
	require.NoError(t, os.WriteFile(filepath.Join(path, "compose.yaml"), []byte("name: ext\nservices:\n  app:\n    image: registry.example.com/app:1\n"), 0644))
	var target *activity.RuntimeTargetError
	require.ErrorAs(t, admitErr(f, parentStart(f, old.Digest)), &target)
	require.Equal(t, "runtime.target-changed", target.Code)
	require.Empty(t, runtimeEffectEvents(f.http.snapshot()))
}

// B3.4: an owner that becomes readable between admission and execution changes the target; no effect runs.
func TestRuntimeParentExecutorRecheck(t *testing.T) {
	f := newRuntimeServicesFixture(t)
	f.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
	warning := imageDTO.NewRuntimeParentWarning(runtimeContainerID, "ext", nil)
	command := parentStart(f, warning.Digest)
	command.ProposedRunID = uuid.NewString()
	command.Target.Name = new("example_stack-app-1")
	require.NoError(t, f.adapter.ExecuteRuntime(t.Context(), command, io.Discard), "the acknowledged state still holds")
	require.Len(t, runtimeEffectEvents(f.http.snapshot()), 1)

	f.project("example-owner", "example-owner", "name: ext\nservices:\n  app:\n    image: registry.example.com/app:1\n")
	command.ProposedRunID = uuid.NewString()
	err := f.adapter.ExecuteRuntime(t.Context(), command, io.Discard)
	var target *activity.RuntimeTargetError
	require.ErrorAs(t, err, &target)
	require.Equal(t, "runtime.target-changed", target.Code)
	require.Len(t, runtimeEffectEvents(f.http.snapshot()), 1, "no effect after the owner became readable")

	f.http.setLabels(map[string]string{"com.docker.compose.project": "other"})
	command.ProposedRunID = uuid.NewString()
	err = f.adapter.ExecuteRuntime(t.Context(), command, io.Discard)
	require.ErrorAs(t, err, &target)
	require.Equal(t, "runtime.parent-unresolved", target.Code, "a digest for another label never waives")
	require.Len(t, runtimeEffectEvents(f.http.snapshot()), 1)
}

func parentResolveRequest(f *remoteIntegration, digest string) activitytypes.RuntimeTargetRequest {
	return activitytypes.RuntimeTargetRequest{Registration: activitytypes.RuntimeExecutorIdentity{ManagerID: f.store.ManagerID, RegistrationID: f.store.RegistrationID, ExecutorGeneration: f.store.ExecutorGeneration},
		Target: activity.RuntimeTarget{Kind: "container", ID: runtimeContainerID}, AcknowledgedUncertainty: digest}
}

// B3.7: over real Direct and Edge transport the agent warns, echoes an equal
// acknowledgement, re-checks the digest on receipt and executes.
func TestRuntimeParentDirectEdgeConfirm(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge], func(t *testing.T) {
			f := newRemoteIntegration(t, isEdge)
			f.agent.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
			f.agent.project("example-peer", "example-peer", unreadableCompose)
			warned, err := f.sender.Resolve(t.Context(), parentResolveRequest(f, ""))
			require.NoError(t, err)
			require.NotNil(t, warned.Parent)
			require.Nil(t, warned.Unparented)
			require.Equal(t, imageDTO.RuntimeParentUnreadable, warned.Parent.Reason)
			require.Equal(t, "example-peer", warned.Parent.Peers[0].Name)
			require.False(t, activity.RuntimeParentFromMetadata(warned).Acknowledged, "a warning never admits on the hub")

			echoed, err := f.sender.Resolve(t.Context(), parentResolveRequest(f, warned.Parent.Digest))
			require.NoError(t, err)
			require.Nil(t, echoed.Parent)
			require.Equal(t, &activitytypes.RuntimeUnparented{Project: "ext", Reason: imageDTO.RuntimeParentUnreadable}, echoed.Unparented)
			require.True(t, activity.RuntimeParentFromMetadata(echoed).Acknowledged)

			command := f.command(activity.RuntimeRestartContainer, activity.RuntimeTarget{Kind: "container", ID: runtimeContainerID})
			command.Options.AcknowledgedUncertainty = warned.Parent.Digest
			admitted, err := f.hub.Admit(t.Context(), command)
			require.NoError(t, err)
			ref := activity.RuntimeRunReference{Store: f.store, RunID: admitted.ActivityID}
			_, err = f.control.Start(t.Context(), ref, command.Options)
			require.NoError(t, err)
			wait, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			require.NoError(t, f.control.WaitDispatch(wait, ref.RunID))
			agentResult, err := f.agent.waitLocal(ref.RunID)
			require.NoError(t, err)
			require.Equal(t, activitytypes.StatusSuccess, agentResult.Status)
			require.EqualValues(t, 1, f.executeCalls.Load())
			require.Len(t, runtimeEffectEvents(f.agent.http.snapshot()), 1)
		})
	}
}

// B3.8: an agent answering a hub below 35 (or without the header) keeps today's
// metadata; the hub then has no warning and the refusal stays non-confirmable.
func TestRuntimeParentMixedVersions(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		for _, header := range []string{"34", ""} {
			t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge]+"/"+map[string]string{"34": "hub34", "": "no-header"}[header], func(t *testing.T) {
				f := newRemoteIntegration(t, isEdge)
				f.agent.http.setLabels(map[string]string{"com.docker.compose.project": "ext"})
				f.handlerMu.Lock()
				inner := f.receiverHandler
				f.receiverHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					r.Header.Del(activitytypes.RuntimeHubContractHeader)
					if header != "" {
						r.Header.Set(activitytypes.RuntimeHubContractHeader, header)
					}
					inner.ServeHTTP(w, r)
				})
				f.handlerMu.Unlock()
				digest := imageDTO.NewRuntimeParentWarning(runtimeContainerID, "ext", nil).Digest
				for _, ack := range []string{"", digest} {
					metadata, err := f.sender.Resolve(t.Context(), parentResolveRequest(f, ack))
					if ack != "" && header == "" {
						require.Error(t, err, "an acknowledgement without a hub announcement is refused")
						continue
					}
					require.NoError(t, err)
					require.Nil(t, metadata.Parent)
					require.Nil(t, metadata.Unparented)
					require.True(t, metadata.ComposeManaged)
					require.Nil(t, metadata.Target.ParentProjectID)
					require.Nil(t, activity.RuntimeParentFromMetadata(metadata))
				}
			})
		}
	}
}
