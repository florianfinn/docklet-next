// Source: docklet-next/issues/765
// Revision: 7f2b85eccf3c79af1fa8795a456e7497628c36bb
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original connection admission and receipt identity proofs.
package activity

import (
	"context"
	"gorm.io/gorm"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestHealthSkipSenderAdmittedSession(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		for _, version := range []int{-1, 0, 29, 30} {
			t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge]+"/"+strconv.Itoa(version), func(t *testing.T) {
				var calls atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"result":"accepted"}`)
				}))
				defer server.Close()
				access := func(ctx context.Context, _ string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
					// Factory advertises v30, but admission observes the replacement session.
					if version != 0 {
						endpoint, admittedVersion := server.URL, version
						if version == -1 {
							endpoint += "/replacement"
							admittedVersion = 30
						}
						ctx = remenv.WithAgentAdmission(ctx, endpoint, admittedVersion)
					}
					return ctx, func() {}, nil
				}
				sender, err := NewRuntimeSender(RuntimeRemoteTarget{EnvironmentID: "example-remote", Endpoint: server.URL, Token: uuid.NewString(), Edge: isEdge, AgentContractVersion: 30}, access, server.Client(), nil)
				require.NoError(t, err)
				id := activitytypes.RuntimeRunIdentity{RuntimeExecutorIdentity: activitytypes.RuntimeExecutorIdentity{ManagerID: "example-manager", RegistrationID: "example-registration", ExecutorGeneration: uuid.NewString()}, RunID: uuid.NewString(), RequestDigest: strings.Repeat("a", 64)}
				answer, err := sender.SkipHealthWait(t.Context(), id)
				if version < 30 {
					require.NoError(t, err)
					require.Equal(t, "unsupported-agent", answer.Reason)
					require.Zero(t, calls.Load())
				} else if !isEdge {
					require.NoError(t, err)
					require.Equal(t, "accepted", answer.Result)
					require.EqualValues(t, 1, calls.Load())
				} else {
					require.Error(t, err)
					require.Zero(t, calls.Load())
				}
			})
		}
	}
}

func TestHealthSkipReceiverAbsentAndIdentity(t *testing.T) {
	f, p := receiverProbeFixture(t)
	c := f.command()
	c.Operation = RuntimeDeployProject
	e := receiverEnvelope(t, c)
	answer, err := f.receiver.SkipHealthWait(t.Context(), e.Identity)
	require.NoError(t, err)
	require.Equal(t, "not-waiting", answer.Reason)
	receiverCounts(t, f, 0, 0, 0)
	receiverExecute(t, f, e)
	b1Await(t, p.entered)
	bad := e.Identity
	bad.RequestDigest = strings.Repeat("f", 64)
	_, err = f.receiver.SkipHealthWait(t.Context(), bad)
	require.Error(t, err)
	answer, err = f.receiver.SkipHealthWait(t.Context(), e.Identity)
	require.NoError(t, err)
	require.Equal(t, "not-waiting", answer.Reason)
	p.unblock()
	receiverWait(t, f, e)
	answer, err = f.receiver.SkipHealthWait(t.Context(), e.Identity)
	require.NoError(t, err)
	require.Equal(t, "finished", answer.Reason)
}

func TestHealthSkipInterruptedRetry(t *testing.T) {
	f := b1Fixture(t)
	c := f.command()
	id := b3Admit(t, f, c)
	b3Phase(t, f, c, id, "executing")
	count, err := f.service.SettleLocalStartup(t.Context(), c.Store)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	answer, err := f.service.SkipHealthWait(t.Context(), RuntimeRunReference{Store: c.Store, RunID: id})
	require.NoError(t, err)
	require.Equal(t, "finished", answer.Reason)
}

func TestHealthSkipWarningOnlySuccessfulSettlement(t *testing.T) {
	for _, state := range []string{"success", "failed", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			f := b1Fixture(t)
			c := f.command()
			id := b3Admit(t, f, c)
			b3Phase(t, f, c, id, "executing")
			code := activitytypes.CodeRuntimeFailed
			if state == "success" {
				code = activitytypes.CodeActivitySuccess
			}
			if state == "cancelled" {
				code = activitytypes.CodeRuntimeCancelled
			}
			require.NoError(t, f.store.svc.db.Model(&Activity{}).Where("id = ?", id).UpdateColumn("metadata", `{"healthWait":{"skippable":true}}`).Error)
			start := b3Receipt(t, f, id).ExecutorStartedAt
			b1Tx(t, f, func(tx *gorm.DB, now time.Time) error {
				_, _, err := runtimeCompleteTxInternal(tx.WithContext(context.WithValue(t.Context(), gateRunContextKey{}, id)), now, b1Identity(t, c, id), runtimeLocalResultInternal{startedAt: start, state: state, code: code, message: "Synthetic terminal result", settledAt: now, healthWaitSkipped: map[string]any{"awaitingVerification": []string{"app"}}})
				return err
			})
			var count int64
			require.NoError(t, f.store.svc.db.Model(&ActivityMessage{}).Where("activity_id = ? AND code = ?", id, healthWaitSkippedCode).Count(&count).Error)
			if state == "success" {
				require.EqualValues(t, 1, count)
			} else {
				require.Zero(t, count)
			}
			require.NotContains(t, b3Activity(t, f, id).Metadata, "healthWait")
		})
	}
}

func TestHealthSkipReplacementTunnelHasNoVerdict(t *testing.T) {
	token := uuid.NewString()
	old := &edge.AgentTunnel{EnvironmentID: "example-remote", APIKeyID: "example", TokenHash: edge.AgentTokenHash(token)}
	replacement := &edge.AgentTunnel{EnvironmentID: "example-remote", APIKeyID: "example", TokenHash: edge.AgentTokenHash(token)}
	registry := edge.NewTunnelRegistry()
	registry.Register("example-remote", replacement)
	access := func(ctx context.Context, _ string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
		ctx = remenv.WithAgentAdmission(ctx, "", 30)
		ctx = edge.WithSessionCredential(ctx, "example", token, nil)
		return edge.WithSessionTunnel(ctx, old), func() {}, nil
	}
	sender, err := NewRuntimeSender(RuntimeRemoteTarget{EnvironmentID: "example-remote", Token: token, Edge: true, AgentContractVersion: 30}, access, nil, registry)
	require.NoError(t, err)
	id := activitytypes.RuntimeRunIdentity{RuntimeExecutorIdentity: activitytypes.RuntimeExecutorIdentity{ManagerID: "example-manager", RegistrationID: "example-registration", ExecutorGeneration: uuid.NewString()}, RunID: uuid.NewString(), RequestDigest: strings.Repeat("a", 64)}
	answer, err := sender.SkipHealthWait(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, "unsupported-agent", answer.Reason)
	pending := 0
	replacement.Pending.Range(func(any, any) bool { pending++; return true })
	require.Zero(t, pending)
}

func TestHealthSkipFactoryOldContractRefusal(t *testing.T) {
	f := remoteFixture(t, &remoteTransportProbe{}, RuntimeReconcileSchedule{})
	f.control.transport = func(context.Context, RuntimeStoreBinding) (RuntimeRemoteTransport, error) {
		return nil, remenv.ErrAgentUpdateRequired
	}
	answer, err := f.service.SkipHealthWait(t.Context(), f.ref)
	require.NoError(t, err)
	require.Equal(t, "unsupported-agent", answer.Reason)
	require.Zero(t, f.probe.executes.Load())
	require.Zero(t, f.probe.cancels.Load())
	require.Zero(t, f.probe.queries.Load())
}

// A receipt whose executor has not started is not waiting: the receiver refuses before asking the
// service, which answers finished for a run without a live executor.
func TestHealthSkipReceiverPendingReceipt(t *testing.T) {
	f, _ := receiverProbeFixture(t)
	c := f.command()
	c.Operation = RuntimeDeployProject
	e := receiverEnvelope(t, c)
	stamp := time.Now().UTC()
	row := RuntimeReceipt{RunID: e.Identity.RunID, Kind: "receipt", StoreGeneration: c.Store.StoreGeneration, ManagerID: c.Store.ManagerID, RegistrationID: c.Store.RegistrationID, EnvironmentID: "0", ExecutorGeneration: c.Store.ExecutorGeneration, RequestDigest: e.Identity.RequestDigest, CallerID: new("operator"), CallerName: new("Operator"), OperationID: new("deploy-project"), TargetKind: new("stack"), TargetID: new("example-project"), TargetName: new("example"), GateScope: new("stack:example-project"), GateKey: new("deploy"), AdmittedAt: &stamp, DispatchState: new("pending"), ExecutorState: new("pending"), FinalWriteAt: stamp, OutputNextSeq: 1}
	require.NoError(t, f.store.svc.db.Create(&row).Error)
	answer, err := f.receiver.SkipHealthWait(t.Context(), e.Identity)
	require.NoError(t, err)
	require.Equal(t, "not-waiting", answer.Reason)
}
