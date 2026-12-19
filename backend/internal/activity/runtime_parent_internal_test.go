// Source: docklet-next/issues/533
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 proofs for the unparented container waiver, its scope lock, intent binding and audit.

package activity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const parentContainerID = "example-unparented"

func parentWarning(t *testing.T) imageDTO.RuntimeParentWarning {
	t.Helper()
	warning := imageDTO.NewRuntimeParentWarning(parentContainerID, "ext", nil)
	require.NotNil(t, warning)
	return *warning
}

// parentFixture resolves the container as unparented; the digest acknowledges only when equal.
func parentFixture(t *testing.T) (*b1FixtureInternal, imageDTO.RuntimeParentWarning) {
	t.Helper()
	store := runtimeFixture(t)
	warning := parentWarning(t)
	resolver := &b1ResolverInternal{}
	service := NewRuntimeService(store.svc, RuntimeAcknowledgedResolverFunc(func(ctx context.Context, target RuntimeTarget, digest string) (RuntimeResolvedTarget, error) {
		resolver.calls.Add(1)
		if target.Kind != "container" {
			return RuntimeResolvedTarget{Target: target}, nil
		}
		return RuntimeResolvedTarget{Target: RuntimeTarget{Kind: "container", ID: target.ID, Name: target.Name}, ComposeManaged: true,
			Parent: &RuntimeParentState{Warning: warning, Acknowledged: digest == warning.Digest}}, nil
	}))
	_, err := service.InitializeGeneration(t.Context())
	require.NoError(t, err)
	return &b1FixtureInternal{store, service, resolver}, warning
}

func parentCommand(f *b1FixtureInternal, operation RuntimeOperation, digest string) RuntimeCommand {
	command := f.command()
	command.Operation = operation
	command.Target = RuntimeTarget{Kind: "container", ID: parentContainerID, Name: new("example-unparented")}
	command.Options.AcknowledgedUncertainty = digest
	return command
}

// B3.3: one predicate; only start, stop and restart of a container may be waived.
func TestRuntimeParentWaiverOperationSet(t *testing.T) {
	warning := parentWarning(t)
	acknowledged := RuntimeResolvedTarget{Target: RuntimeTarget{Kind: "container", ID: parentContainerID}, ComposeManaged: true, Parent: &RuntimeParentState{Warning: warning, Acknowledged: true}}
	fresh := acknowledged
	fresh.Parent = &RuntimeParentState{Warning: warning}
	for _, op := range []RuntimeOperation{RuntimeStartContainer, RuntimeStopContainer, RuntimeRestartContainer} {
		require.NoError(t, runtimeParentRefusal(op, acknowledged), op)
		var problem *imageDTO.OperationError
		require.ErrorAs(t, runtimeParentRefusal(op, fresh), &problem, op)
		require.Equal(t, "runtime.parent-unresolved", problem.Problem.Code)
		require.Equal(t, 409, problem.Status)
		require.Equal(t, warning.Digest, problem.Problem.Parent.Digest)
	}
	for _, op := range []RuntimeOperation{RuntimeRecreateContainer, RuntimeRedeployContainer, RuntimeUpdateContainer, RuntimeRestoreContainerImage,
		RuntimeDeployProject, RuntimeRedeployProject, RuntimeStopProject, RuntimeDownProject, RuntimeRestartProject, RuntimeUpdateProject, RuntimeRestoreProject} {
		for _, resolved := range []RuntimeResolvedTarget{acknowledged, fresh} {
			var target *RuntimeTargetError
			require.ErrorAs(t, runtimeParentRefusal(op, resolved), &target, op)
			require.Equal(t, "runtime.parent-unresolved", target.Code, op)
		}
	}
	// An empty label or a legacy port carries no warning: hard for every operation.
	bare := RuntimeResolvedTarget{Target: acknowledged.Target, ComposeManaged: true}
	var target *RuntimeTargetError
	require.ErrorAs(t, runtimeParentRefusal(RuntimeStartContainer, bare), &target)
	parented := RuntimeResolvedTarget{Target: RuntimeTarget{Kind: "container", ID: parentContainerID, ParentProjectID: new("example-stack")}, ComposeManaged: true}
	require.NoError(t, runtimeParentRefusal(RuntimeRecreateContainer, parented))
}

// B3.5: an acknowledged unparented admission is busy while a stack run named like the
// label is active on the same registration; other names and registrations stay free.
func TestRuntimeParentScopeLockStackRun(t *testing.T) {
	for _, tc := range []struct {
		name, stackName, registration string
		busy                          bool
	}{{"same-name", "ext", "example-registration", true}, {"other-name", "other", "example-registration", false}, {"other-registration", "ext", "example-other-registration", false}} {
		t.Run(tc.name, func(t *testing.T) {
			f, warning := parentFixture(t)
			stack := f.command()
			stack.Target = RuntimeTarget{Kind: "stack", ID: "example-stack", Name: new(tc.stackName)}
			stack.Store.RegistrationID = tc.registration
			_, err := f.service.Admit(t.Context(), stack)
			require.NoError(t, err)
			before := runtimeBoundarySnapshot(t, f.store)
			result, err := f.service.Admit(t.Context(), parentCommand(f, RuntimeStartContainer, warning.Digest))
			if !tc.busy {
				require.NoError(t, err)
				return
			}
			b1Zero(t, result)
			var busy *GateConflict
			require.ErrorAs(t, err, &busy)
			require.Equal(t, string(activitytypes.CodeRunBusy), busy.Code)
			require.Equal(t, before, runtimeBoundarySnapshot(t, f.store))
		})
	}
}

// B3.6: the digest is part of the intent; a retained key with another digest is a mismatch.
func TestRuntimeParentDigestBindsIntent(t *testing.T) {
	f, warning := parentFixture(t)
	command := parentCommand(f, RuntimeStartContainer, warning.Digest)
	other := command
	other.Options.AcknowledgedUncertainty = strings.Repeat("a", 64)
	first, err := runtimeCanonicalizeInternal(command)
	require.NoError(t, err)
	second, err := runtimeCanonicalizeInternal(other)
	require.NoError(t, err)
	require.NotEqual(t, first.digest, second.digest)
	require.NotEqual(t, first.gateKey, second.gateKey)

	admitted, err := f.service.Admit(t.Context(), command)
	require.NoError(t, err)
	result, err := f.service.Admit(t.Context(), other)
	b1Mismatch(t, result, err, admitted.ActivityID)
}

// B3.9: one audit message per confirmed run, also when the same request is retried.
func TestRuntimeParentAuditOncePerRun(t *testing.T) {
	f, warning := parentFixture(t)
	command := parentCommand(f, RuntimeRestartContainer, warning.Digest)
	first, err := f.service.Admit(t.Context(), command)
	require.NoError(t, err)
	command.ProposedRunID = uuid.NewString()
	retry, err := f.service.Admit(t.Context(), command)
	require.NoError(t, err)
	require.Equal(t, activitytypes.CodeRunJoined, retry.Code)
	var messages []ActivityMessage
	require.NoError(t, f.store.svc.db.Where("activity_id = ? AND code = ?", first.ActivityID, "runtime.parent-acknowledged").Find(&messages).Error)
	require.Len(t, messages, 1)
	require.Equal(t, "ext", messages[0].Payload["project"])
	require.Equal(t, imageDTO.RuntimeParentExternal, messages[0].Payload["reason"])
	var receipt RuntimeReceipt
	require.NoError(t, f.store.svc.db.First(&receipt, "run_id = ?", first.ActivityID).Error)
	require.Equal(t, warning.Digest, receipt.AcknowledgedUncertainty)
	// Replaying the evidence write (a retried transaction) keeps the single message.
	b1Tx(t, f, func(tx *gorm.DB, now time.Time) error {
		return runtimeParentEvidenceTx(tx, now, first.ActivityID, &RuntimeParentState{Warning: warning, Acknowledged: true})
	})
	require.NoError(t, f.store.svc.db.Model(&ActivityMessage{}).Where("activity_id = ? AND code = ?", first.ActivityID, "runtime.parent-acknowledged").Find(&messages).Error)
	require.Len(t, messages, 1)
}

// Unacknowledged admissions carry the fresh warning and write nothing.
func TestRuntimeParentUnacknowledgedAdmission(t *testing.T) {
	f, warning := parentFixture(t)
	before := runtimeBoundarySnapshot(t, f.store)
	for _, digest := range []string{"", strings.Repeat("b", 64)} {
		result, err := f.service.Admit(t.Context(), parentCommand(f, RuntimeStopContainer, digest))
		b1Zero(t, result)
		var problem *imageDTO.OperationError
		require.ErrorAs(t, err, &problem)
		require.Equal(t, warning, *problem.Problem.Parent)
	}
	require.Equal(t, before, runtimeBoundarySnapshot(t, f.store))
}

func TestRuntimeParentFromMetadataNeedsEcho(t *testing.T) {
	warning := parentWarning(t)
	require.Nil(t, RuntimeParentFromMetadata(activitytypes.RuntimeTargetMetadata{}))
	fresh := RuntimeParentFromMetadata(activitytypes.RuntimeTargetMetadata{Parent: &warning})
	require.False(t, fresh.Acknowledged)
	echo := RuntimeParentFromMetadata(activitytypes.RuntimeTargetMetadata{Unparented: &activitytypes.RuntimeUnparented{Project: "ext", Reason: imageDTO.RuntimeParentExternal}})
	require.True(t, echo.Acknowledged)
	resolved := RuntimeResolvedTarget{Target: RuntimeTarget{Kind: "container", ID: parentContainerID}, ComposeManaged: true, Parent: fresh}
	require.Error(t, runtimeParentRefusal(RuntimeStartContainer, resolved), "a warning without the echo never admits")
	resolved.Parent = echo
	require.NoError(t, runtimeParentRefusal(RuntimeStartContainer, resolved))
}

func parentHTTP(t *testing.T, f *b1FixtureInternal, resolve func(digest string) RuntimeResolvedTarget) *RuntimeHTTPService {
	t.Helper()
	store := f.command().Store
	h, err := NewRuntimeHTTPService(f.service, RuntimeHTTPPorts{ApplicationContext: t.Context(), GuardContainer: func(context.Context, string, string) error { return nil },
		Store:         func(context.Context, string) (RuntimeStoreBinding, error) { return store, nil },
		PrepareTarget: func(context.Context, string, RuntimeTarget) (RuntimeResolvedTarget, error) { return resolve(""), nil },
		PrepareAcknowledgedTarget: func(_ context.Context, _ string, _ RuntimeTarget, digest string) (RuntimeResolvedTarget, error) {
			return resolve(digest), nil
		}})
	require.NoError(t, err)
	h.SetReady(true)
	return h
}

func parentGrants(actor usertypes.Actor) context.Context {
	ps := authz.NewPermissionSet()
	for _, grant := range []string{authz.PermContainersStart, authz.PermContainersStop, authz.PermContainersRestart, authz.PermContainersRedeploy, authz.PermContainersEdit, authz.PermActivitiesRead} {
		ps.AddEnv("0", grant)
	}
	ctx := context.WithValue(context.Background(), middleware.ContextKeyUserPermissions, ps)
	return context.WithValue(ctx, usertypes.CurrentUserContextKey{}, &actor)
}

// B3.3 and B3.11 at the HTTP service: a valid digest never waives redeploy; a parent
// that resolves again admits normally without an audit message.
func TestRuntimeParentHTTPAdmission(t *testing.T) {
	f, warning := parentFixture(t)
	resolvedParent := false
	h := parentHTTP(t, f, func(digest string) RuntimeResolvedTarget {
		target := RuntimeTarget{Kind: "container", ID: parentContainerID, Name: new("example-unparented")}
		if resolvedParent {
			target.ParentProjectID = new("example-stack")
			return RuntimeResolvedTarget{Target: target, ComposeManaged: true}
		}
		return RuntimeResolvedTarget{Target: target, ComposeManaged: true, Parent: &RuntimeParentState{Warning: warning, Acknowledged: digest == warning.Digest}}
	})
	ctx := parentGrants(f.command().Actor)
	target := RuntimeTarget{Kind: "container", ID: parentContainerID}
	_, _, err := h.admit(ctx, "0", "", RuntimeRedeployContainer, target, RuntimeOptions{AcknowledgedUncertainty: warning.Digest})
	var refused *RuntimeTargetError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, "runtime.parent-unresolved", refused.Code)
	_, _, err = h.admit(ctx, "0", "", RuntimeStartContainer, target, RuntimeOptions{})
	require.Equal(t, warning, *parentProblem(t, err))
	require.Empty(t, runtimeBoundarySnapshot(t, f.store).Receipts)

	resolvedParent = true
	f.service.resolver = RuntimeAcknowledgedResolverFunc(func(context.Context, RuntimeTarget, string) (RuntimeResolvedTarget, error) {
		return RuntimeResolvedTarget{Target: RuntimeTarget{Kind: "container", ID: parentContainerID, Name: new("example-unparented"), ParentProjectID: new("example-stack")}, ComposeManaged: true}, nil
	})
	result, _, err := h.admit(ctx, "0", "", RuntimeStartContainer, target, RuntimeOptions{AcknowledgedUncertainty: warning.Digest})
	require.NoError(t, err)
	var messages int64
	require.NoError(t, f.store.svc.db.Model(&ActivityMessage{}).Where("activity_id = ? AND code = ?", result.ActivityID, "runtime.parent-acknowledged").Count(&messages).Error)
	require.Zero(t, messages)
}

func parentProblem(t *testing.T, err error) *imageDTO.RuntimeParentWarning {
	t.Helper()
	var problem *imageDTO.OperationError
	require.ErrorAs(t, err, &problem)
	require.Equal(t, "runtime.parent-unresolved", problem.Problem.Code)
	return problem.Problem.Parent
}

// The web consumer fixture is this producer's exact response body.
func TestRuntimeParentRefusalFixture(t *testing.T) {
	peers := []imageDTO.RuntimeIdentityPeer{{PeerID: "example-peer", Name: "Example peer", Reason: "compose.identity-unreadable"}, {PeerID: "example-env", Name: "Example env", Reason: "compose.env-file-missing", File: "config/app.env"}}
	warning := imageDTO.NewRuntimeParentWarning(parentContainerID, "ext", peers)
	resolved := RuntimeResolvedTarget{Target: RuntimeTarget{Kind: "container", ID: parentContainerID}, ComposeManaged: true, Parent: &RuntimeParentState{Warning: *warning}}
	var problem *imageDTO.OperationError
	require.ErrorAs(t, runtimeParentRefusal(RuntimeRestartContainer, resolved), &problem)
	body, err := json.Marshal(problem)
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "types", "activity", "testdata", "runtime-parent-refusal.json"))
	require.NoError(t, err)
	var fixture struct {
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
	}
	require.NoError(t, json.Unmarshal(raw, &fixture))
	require.Equal(t, problem.Status, fixture.Status)
	require.JSONEq(t, string(body), string(fixture.Body))
}

// B3.8 on the hub: only a contract 35 agent may send the warning or the echo, and an
// echo answers only an acknowledgement; unsafe warnings are dropped.
func TestRuntimeParentSenderGate(t *testing.T) {
	warning := parentWarning(t)
	for _, tc := range []struct {
		name     string
		contract int
		digest   string
		answer   activitytypes.RuntimeTargetMetadata
		fail     bool
		parent   bool
	}{
		{"warning-35", 35, "", activitytypes.RuntimeTargetMetadata{Parent: &warning}, false, true},
		{"warning-34", 34, "", activitytypes.RuntimeTargetMetadata{Parent: &warning}, true, false},
		{"echo-35", 35, warning.Digest, activitytypes.RuntimeTargetMetadata{Unparented: &activitytypes.RuntimeUnparented{Project: "ext", Reason: imageDTO.RuntimeParentExternal}}, false, false},
		{"echo-without-ack", 35, "", activitytypes.RuntimeTargetMetadata{Unparented: &activitytypes.RuntimeUnparented{Project: "ext", Reason: imageDTO.RuntimeParentExternal}}, true, false},
		{"echo-34", 34, warning.Digest, activitytypes.RuntimeTargetMetadata{Unparented: &activitytypes.RuntimeUnparented{Project: "ext", Reason: imageDTO.RuntimeParentExternal}}, true, false},
		{"echo-unsafe", 35, warning.Digest, activitytypes.RuntimeTargetMetadata{Unparented: &activitytypes.RuntimeUnparented{Project: "/srv/private", Reason: imageDTO.RuntimeParentExternal}}, true, false},
		{"both", 35, warning.Digest, activitytypes.RuntimeTargetMetadata{Parent: &warning, Unparented: &activitytypes.RuntimeUnparented{Project: "ext", Reason: imageDTO.RuntimeParentExternal}}, true, false},
		{"unsafe-warning", 35, "", activitytypes.RuntimeTargetMetadata{Parent: &imageDTO.RuntimeParentWarning{Project: "ext", Reason: imageDTO.RuntimeParentUnreadable, Digest: warning.Digest}}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := strings.Repeat("c", 64)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				answer := tc.answer
				answer.Target, answer.ComposeManaged = RuntimeTarget{Kind: "container", ID: id}, true
				w.Header().Set("Content-Type", "application/json")
				require.NoError(t, json.NewEncoder(w).Encode(answer))
			}))
			defer server.Close()
			access := func(ctx context.Context, _ string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
				return ctx, func() {}, nil
			}
			sender, err := NewRuntimeSender(RuntimeRemoteTarget{EnvironmentID: "example-remote", Endpoint: server.URL, Token: uuid.NewString(), AgentContractVersion: tc.contract}, access, server.Client(), nil)
			require.NoError(t, err)
			metadata, err := sender.Resolve(t.Context(), activitytypes.RuntimeTargetRequest{Target: RuntimeTarget{Kind: "container", ID: id}, AcknowledgedUncertainty: tc.digest})
			if tc.fail {
				require.ErrorIs(t, err, ErrRuntimeTransport)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.parent, metadata.Parent != nil)
		})
	}
}

// BE2.3 on the hub: the unreadable .env reason is kept only from contract 35 agents and only in its fixed shape.
func TestRuntimeEnvUnreadableSenderGate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		contract int
		detail   *imageDTO.RuntimeEnvUnreadable
		kept     bool
	}{
		{"agent-35", 35, &imageDTO.RuntimeEnvUnreadable{Code: "project.env-unreadable", File: ".env", UID: 1000, GID: 1000}, true},
		{"agent-34", 34, &imageDTO.RuntimeEnvUnreadable{Code: "project.env-unreadable", File: ".env", UID: 1000, GID: 1000}, false},
		{"host-path", 35, &imageDTO.RuntimeEnvUnreadable{Code: "project.env-unreadable", File: "/srv/private/.env", UID: 1000, GID: 1000}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				problem := imageDTO.Failure("runtime.target-unavailable", 409)
				problem.Problem.EnvUnreadable = tc.detail
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(409)
				require.NoError(t, json.NewEncoder(w).Encode(problem))
			}))
			defer server.Close()
			access := func(ctx context.Context, _ string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
				return ctx, func() {}, nil
			}
			sender, err := NewRuntimeSender(RuntimeRemoteTarget{EnvironmentID: "example-remote", Endpoint: server.URL, Token: uuid.NewString(), AgentContractVersion: tc.contract}, access, server.Client(), nil)
			require.NoError(t, err)
			_, err = sender.Resolve(t.Context(), activitytypes.RuntimeTargetRequest{Target: RuntimeTarget{Kind: "stack", ID: "example-stack"}})
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.Equal(t, "runtime.target-unavailable", problem.Problem.Code)
			require.Equal(t, tc.kept, problem.Problem.EnvUnreadable != nil)
		})
	}
}
