// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 admission, hub read and contract-gate proofs (B1.2, B1.3, B1.6, B1.8).

package activity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/florianfinn/docklet-next/backend/internal/activity/preparation"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// preparationGrants holds every stack update grant on each named environment.
func preparationGrants(actor user.Actor, environments ...string) context.Context {
	ps := authz.NewPermissionSet()
	for _, env := range environments {
		for _, grant := range []string{authz.PermProjectsDeploy, authz.PermProjectsUpdate, authz.PermImagesPull, authz.PermImageUpdatesCheck, authz.PermActivitiesRead} {
			ps.AddEnv(env, grant)
		}
	}
	ctx := context.WithValue(context.Background(), middleware.ContextKeyUserPermissions, ps)
	return context.WithValue(ctx, user.CurrentUserContextKey{}, &actor)
}

type preparationProbe struct {
	mu        sync.Mutex
	reporters []bool
	keys      []string
}

// preparationHTTP builds an admission whose preflight seeds two rows and reports
// whether its context carried a record.
func preparationHTTP(t *testing.T, release <-chan struct{}) (*b1FixtureInternal, *RuntimeHTTPService, RuntimeCommand, *preparationProbe) {
	t.Helper()
	probe := &preparationProbe{}
	f := b2Fixture(t, t.Context(), func(context.Context, RuntimeCommand, io.Writer) error {
		if release != nil {
			<-release
		}
		return nil
	})
	c := imageCommand(f.command(), RuntimeUpdateProject)
	prepare := func(ctx context.Context, _ string, _ RuntimeTarget, _ RuntimeStoreBinding, _ dto.LifecycleRequest) (*dto.LifecycleIntent, error) {
		report := preparation.FromContext(ctx)
		_, live := report.(*preparation.Handle)
		probe.mu.Lock()
		probe.reporters = append(probe.reporters, live)
		probe.keys = append(probe.keys, preparation.KeyFromContext(ctx))
		probe.mu.Unlock()
		report.Seed([]string{"app", "db"})
		report.Report("app", dto.PreparationUpdate)
		return c.Options.Lifecycle, nil
	}
	h, err := NewRuntimeHTTPService(f.service, RuntimeHTTPPorts{ApplicationContext: t.Context(), Store: func(context.Context, string) (RuntimeStoreBinding, error) { return c.Store, nil }, PrepareTarget: func(context.Context, string, RuntimeTarget) (RuntimeResolvedTarget, error) {
		return RuntimeResolvedTarget{Target: c.Target}, nil
	}, PrepareLifecycle: prepare})
	require.NoError(t, err)
	h.SetReady(true)
	return f, h, c, probe
}

func (p *preparationProbe) snapshot() ([]bool, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]bool{}, p.reporters...), append([]string{}, p.keys...)
}

func requirePreparationAbsent(t *testing.T, got dto.UpdatePreparation, err error) {
	t.Helper()
	require.NoError(t, err)
	require.False(t, got.Available)
	require.Empty(t, got.Services)
}

// B1.3 (hub): the reader must be the starting actor on the same environment and project.
func TestPreparationHubReadBindsActorProjectAndEnvironment(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	_, h, c, _ := preparationHTTP(t, release)
	seed := RuntimeOptions{Lifecycle: &dto.LifecycleIntent{Request: c.Options.Lifecycle.Request}}
	_, _, err := h.admit(preparationGrants(c.Actor, "0"), "0", c.Key, c.Operation, c.Target, seed)
	require.NoError(t, err)

	got, err := h.readPreparationInternal(preparationGrants(c.Actor, "0"), "0", c.Target.ID, c.Key)
	require.NoError(t, err)
	require.True(t, got.Available)
	require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationUpdate}, {Name: "db", State: dto.PreparationWaiting}}, got.Services)

	other := c.Actor
	other.ID = "other-actor"
	got, err = h.readPreparationInternal(preparationGrants(other, "0"), "0", c.Target.ID, c.Key)
	requirePreparationAbsent(t, got, err)
	got, err = h.readPreparationInternal(preparationGrants(c.Actor, "0"), "0", "other-stack", c.Key)
	requirePreparationAbsent(t, got, err)
	got, err = h.readPreparationInternal(preparationGrants(c.Actor, "0", "other-host"), "other-host", c.Target.ID, c.Key)
	requirePreparationAbsent(t, got, err)
	got, err = h.readPreparationInternal(preparationGrants(c.Actor, "0"), "0", c.Target.ID, uuid.NewString())
	requirePreparationAbsent(t, got, err)
}

// B1.2: a malformed key is a 400 before any lookup; missing grants are a 403.
func TestPreparationHubReadRefusesBadKeysAndMissingGrants(t *testing.T) {
	_, h, c, _ := preparationHTTP(t, nil)
	for _, key := range []string{"not-a-uuid", strings.ToUpper(uuid.NewString()), ""} {
		_, err := h.readPreparationInternal(preparationGrants(c.Actor, "0"), "0", c.Target.ID, key)
		var status huma.StatusError
		require.ErrorAs(t, err, &status, key)
		require.Equal(t, 400, status.GetStatus(), key)
	}
	_, err := h.readPreparationInternal(preparationGrants(c.Actor, "1"), "0", c.Target.ID, uuid.NewString())
	var status huma.StatusError
	require.ErrorAs(t, err, &status)
	require.Equal(t, 403, status.GetStatus())
}

// B1.8: a retained retry and a policy admission run no fresh preflight record.
func TestPreparationOnlyForFreshInteractivePreflights(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	f, h, c, probe := preparationHTTP(t, release)
	seed := RuntimeOptions{Lifecycle: &dto.LifecycleIntent{Request: c.Options.Lifecycle.Request}}
	ctx := preparationGrants(c.Actor, "0")
	accepted, _, err := h.admit(ctx, "0", c.Key, c.Operation, c.Target, seed)
	require.NoError(t, err)
	reporters, _ := probe.snapshot()
	require.Equal(t, []bool{true}, reporters, "the fresh preflight reports into its record")

	// A retained retry must neither re-run the preflight nor reset the record.
	_, _, err = h.admit(ctx, "0", c.Key, c.Operation, c.Target, seed)
	require.NoError(t, err)
	reporters, _ = probe.snapshot()
	require.Equal(t, []bool{true}, reporters, "a retained retry runs no preflight")
	got, err := h.readPreparationInternal(ctx, "0", c.Target.ID, c.Key)
	require.NoError(t, err)
	require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationUpdate}, {Name: "db", State: dto.PreparationWaiting}}, got.Services, "the retained retry keeps the original record")

	// The policy admission starts only after the first run settled, so no stack exclusion refuses it first.
	unblock()
	_, err = b2Wait(t, f, c, accepted.ActivityID)
	require.NoError(t, err)
	policyKey := uuid.NewString()
	policy := RuntimeOptions{Lifecycle: &dto.LifecycleIntent{Request: c.Options.Lifecycle.Request, Policy: &dto.PolicyBinding{PolicyID: "policy", Revision: 1, JobRunID: "window", ChildID: uuid.NewString()}}}
	_, _, _ = h.admit(ctx, "0", policyKey, c.Operation, c.Target, policy)
	reporters, _ = probe.snapshot()
	require.Equal(t, []bool{true, false}, reporters, "a scheduled admission carries no reporter")
	got, err = h.readPreparationInternal(ctx, "0", c.Target.ID, policyKey)
	requirePreparationAbsent(t, got, err)
}

// A remote preflight forwards its key; the hub record reads through the executor port.
func TestPreparationRemoteAdmissionForwardsKey(t *testing.T) {
	f, _, c, probe := preparationHTTP(t, nil)
	var forwarded atomic.Value
	h, err := NewRuntimeHTTPService(f.service, RuntimeHTTPPorts{ApplicationContext: t.Context(), Store: func(context.Context, string) (RuntimeStoreBinding, error) {
		store := c.Store
		store.EnvironmentID = "remote-host"
		return store, nil
	}, PrepareTarget: func(context.Context, string, RuntimeTarget) (RuntimeResolvedTarget, error) {
		return RuntimeResolvedTarget{Target: c.Target}, nil
	}, PrepareLifecycle: func(ctx context.Context, _ string, _ RuntimeTarget, _ RuntimeStoreBinding, _ dto.LifecycleRequest) (*dto.LifecycleIntent, error) {
		_, live := preparation.FromContext(ctx).(*preparation.Handle)
		require.False(t, live, "the hub keeps no rows for a remote preflight")
		forwarded.Store(preparation.KeyFromContext(ctx))
		return nil, imageDTO.Failure("update.check-unavailable", 503)
	}, ReadPreparation: func(_ context.Context, env string, identity activitytypes.RuntimeExecutorIdentity, target, key string) (dto.UpdatePreparation, error) {
		require.Equal(t, "remote-host", env)
		require.Equal(t, activitytypes.RuntimeExecutorIdentity{ManagerID: c.Store.ManagerID, RegistrationID: c.Store.RegistrationID, ExecutorGeneration: c.Store.ExecutorGeneration}, identity)
		require.Equal(t, c.Target.ID, target)
		return dto.UpdatePreparation{Available: true, Services: []dto.PreparationService{{Name: "app", State: dto.PreparationFailed}}}, nil
	}})
	require.NoError(t, err)
	h.SetReady(true)
	_ = probe
	ctx := preparationGrants(c.Actor, "remote-host")
	_, _, err = h.admit(ctx, "remote-host", c.Key, c.Operation, c.Target, RuntimeOptions{Lifecycle: &dto.LifecycleIntent{Request: c.Options.Lifecycle.Request}})
	require.Error(t, err, "the synchronous refusal stays")
	require.Equal(t, c.Key, forwarded.Load())
	got, err := h.readPreparationInternal(ctx, "remote-host", c.Target.ID, c.Key)
	require.NoError(t, err)
	require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationFailed}}, got.Services)
	other := c.Actor
	other.ID = "other-actor"
	got, err = h.readPreparationInternal(preparationGrants(other, "remote-host"), "remote-host", c.Target.ID, c.Key)
	requirePreparationAbsent(t, got, err)
}

// B1.6: an executor below contract 34 never receives the key and is never asked for progress.
func TestPreparationKeyOnlyForContract34(t *testing.T) {
	for _, version := range []int{33, 34} {
		var bodies []map[string]any
		var reads atomic.Int32
		var mu sync.Mutex
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				reads.Add(1)
				_, _ = io.WriteString(w, `{"available":true,"services":[{"name":"app","state":"checking"}]}`)
				return
			}
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			mu.Lock()
			bodies = append(bodies, body)
			mu.Unlock()
			metadata, _ := json.Marshal(activitytypes.RuntimeTargetMetadata{Target: RuntimeTarget{Kind: "stack", ID: "example-stack", Name: new("example")}})
			_, _ = w.Write(metadata)
		}))
		access := func(ctx context.Context, _ string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
			return remenv.WithAgentAdmission(ctx, server.URL, version), func() {}, nil
		}
		sender, err := NewRuntimeSender(RuntimeRemoteTarget{EnvironmentID: "example-remote", Endpoint: server.URL, Token: uuid.NewString(), AgentContractVersion: version}, access, server.Client(), nil)
		require.NoError(t, err)
		key := uuid.NewString()
		identity := activitytypes.RuntimeExecutorIdentity{ManagerID: "example-manager", RegistrationID: "example-registration", ExecutorGeneration: uuid.NewString()}
		_, err = sender.Resolve(t.Context(), activitytypes.RuntimeTargetRequest{Registration: identity, Target: RuntimeTarget{Kind: "stack", ID: "example-stack"}, Lifecycle: &dto.LifecycleRequest{ExpectedRevision: strings.Repeat("a", 64)}, PreparationKey: key})
		require.NoError(t, err)
		got, err := sender.Preparation(t.Context(), identity, "example-stack", key)
		require.NoError(t, err)
		server.Close()
		require.Len(t, bodies, 1)
		if version == 33 {
			require.NotContains(t, bodies[0], "preparationKey", "a v33 agent rejects unknown fields")
			require.Zero(t, reads.Load())
			require.False(t, got.Available)
		} else {
			require.Equal(t, key, bodies[0]["preparationKey"])
			require.EqualValues(t, 1, reads.Load())
			require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationChecking}}, got.Services)
		}
	}
}

// An agent answer outside the vocabulary or bounds never reaches the browser.
func TestPreparationSenderValidatesAnswers(t *testing.T) {
	for _, body := range []string{`{"available":true,"services":[{"name":"app","state":"pulling"}]}`, `{"available":false,"services":[{"name":"app","state":"waiting"}]}`, `{"available":true}`, `{"available":true,"services":[{"name":" app","state":"waiting"}]}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}))
		access := func(ctx context.Context, _ string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
			return ctx, func() {}, nil
		}
		sender, err := NewRuntimeSender(RuntimeRemoteTarget{EnvironmentID: "example-remote", Endpoint: server.URL, Token: uuid.NewString(), AgentContractVersion: 34}, access, server.Client(), nil)
		require.NoError(t, err)
		got, err := sender.Preparation(t.Context(), activitytypes.RuntimeExecutorIdentity{ManagerID: "m", RegistrationID: "r", ExecutorGeneration: "g"}, "example-stack", uuid.NewString())
		server.Close()
		require.ErrorIs(t, err, ErrRuntimeTransport, body)
		require.False(t, got.Available)
	}
}
