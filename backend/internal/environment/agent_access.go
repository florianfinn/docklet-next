// Source: docklet-next/issues/81
// Revision: 6310cbbb69b086b7dd8e68a2d3431e01b89afbb2
// Retrieved: 2026-10-17
// License: Apache-2.0
// Deviations: Original host registration implementation. M19 #355 online transition announced on every authenticated online write; optional-module foundation and complete Edge command admission (#472).

package environment

import (
	"context"
	"errors"
	"github.com/florianfinn/docklet-next/types/features"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	"github.com/florianfinn/docklet-next/types/contract"
	environmenttypes "github.com/florianfinn/docklet-next/types/environment"
	checkDTO "github.com/florianfinn/docklet-next/types/imageupdate"
	"github.com/florianfinn/docklet-next/types/version"
	"gorm.io/gorm"
)

var ErrAgentUpdateRequired = remenv.ErrAgentUpdateRequired

type agentSession struct {
	token         string
	endpoint      string
	keyID         string
	verdictTunnel *edge.AgentTunnel
	checkMu       sync.Mutex
	check         *agentCheck
	checked       bool
	info          *version.Info
	verdict       error
	ctx           context.Context
	cancel        context.CancelFunc
}

type agentCheck struct {
	done   chan struct{}
	force  bool
	info   *version.Info
	tunnel *edge.AgentTunnel
	err    error
}

type agentReport struct {
	report environmenttypes.AgentReport
}

type agentRuntime struct {
	// Never take agentRuntime.mu inside a DB transaction: session replacement reads the DB under this lock.
	mu       sync.Mutex
	sessions map[string]*agentSession
	reports  map[string]agentReport
}

// AgentAccess revalidates credentials and compatibility before any agent operation.
func (s *EnvironmentService) AgentAccess(ctx context.Context, id string, token *string, method, path string) (context.Context, context.CancelFunc, error) {
	env, err := s.GetEnvironmentByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if !env.Enabled || env.AccessToken == nil || token == nil || *env.AccessToken != *token {
		return nil, nil, ErrInvalidEnvironmentAccessToken
	}
	keyID := ""
	if env.ApiKeyID != nil {
		keyID = *env.ApiKeyID
	}
	session, err := s.agentSessionFor(ctx, env)
	if err != nil {
		return nil, nil, err
	}
	boundCtx := edge.WithSessionCredential(ctx, keyID, *env.AccessToken, s.edgeSessionCurrent)
	requestCtx, cancel := context.WithCancel(boundCtx)
	stop := context.AfterFunc(session.ctx, cancel)
	cleanup := func() { stop(); cancel() }
	if !contract.AgentRecoveryRoute(method, path) {
		var tunnel *edge.AgentTunnel
		var info *version.Info
		if info, tunnel, err = s.checkAgentCompatibility(requestCtx, id, session, false); err != nil {
			cleanup()
			return nil, nil, err
		}
		if route, _, _ := strings.Cut(path, "?"); method == http.MethodGet && route == checkDTO.LocalCheckAgentPath {
			if info == nil || info.AgentContractVersion < checkDTO.LocalCheckMinimumContract {
				cleanup()
				return nil, nil, ErrAgentUpdateRequired
			}
		}
		if module, ok := features.ForPath(path); ok {
			if info == nil || !contract.ModuleCompatible(info.AgentContractVersion, info.AgentContractFingerprint) || (env.IsEdge && (tunnel == nil || !edge.HasModuleCommands(tunnel.Capabilities, module.ID))) {
				cleanup()
				return nil, nil, ErrAgentUpdateRequired
			}
		}
		if info != nil {
			requestCtx = remenv.WithAgentAdmission(requestCtx, session.endpoint, info.AgentContractVersion)
		}
		if tunnel != nil {
			requestCtx = edge.WithSessionTunnel(requestCtx, tunnel)
		}
	}
	if err = requestCtx.Err(); err != nil {
		cleanup()
		return nil, nil, err
	}
	return requestCtx, cleanup, nil
}

func (s *EnvironmentService) agentSessionFor(ctx context.Context, env *Environment) (*agentSession, error) {
	keyID := ""
	if env.ApiKeyID != nil {
		keyID = *env.ApiKeyID
	}
	s.agentRuntime.mu.Lock()
	defer s.agentRuntime.mu.Unlock()
	if s.agentRuntime.sessions == nil {
		s.agentRuntime.sessions = make(map[string]*agentSession)
	}
	session := s.agentRuntime.sessions[env.ID]
	if session == nil || session.token != *env.AccessToken || session.endpoint != env.ApiUrl || session.keyID != keyID {
		if session != nil {
			// Re-read under the lock before a credential observer can revoke another session.
			current, err := s.GetEnvironmentByID(ctx, env.ID)
			if err != nil {
				return nil, err
			}
			currentKeyID := ""
			if current.ApiKeyID != nil {
				currentKeyID = *current.ApiKeyID
			}
			if !current.Enabled || current.AccessToken == nil || *current.AccessToken != *env.AccessToken || current.ApiUrl != env.ApiUrl || currentKeyID != keyID {
				return nil, ErrInvalidEnvironmentAccessToken
			}
			session.cancel()
		}
		sessionCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		session = &agentSession{token: *env.AccessToken, endpoint: env.ApiUrl, keyID: keyID, ctx: sessionCtx, cancel: cancel}
		s.agentRuntime.sessions[env.ID] = session
	}
	return session, nil
}

// CheckAgentCompatibility refreshes the session verdict on health checks and Edge connect.
func (s *EnvironmentService) CheckAgentCompatibility(ctx context.Context, id string) (*version.Info, error) {
	env, err := s.GetEnvironmentByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !env.Enabled || env.AccessToken == nil {
		return nil, ErrInvalidEnvironmentAccessToken
	}
	session, err := s.agentSessionFor(ctx, env)
	if err != nil {
		return nil, err
	}
	info, _, err := s.checkAgentCompatibility(ctx, id, session, true)
	return info, err
}

// Verdicts belong to a concrete connection; tunnel changes never revoke the credential session.
func (s *EnvironmentService) checkAgentCompatibility(ctx context.Context, id string, session *agentSession, force bool) (*version.Info, *edge.AgentTunnel, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	session.checkMu.Lock()
	if check := session.check; check != nil {
		session.checkMu.Unlock()
		info, tunnel, err := waitAgentCheck(ctx, session, check)
		// An ordinary check can reuse a cached verdict; explicit refreshes must bypass it.
		if force && !check.force && (err == nil || errors.Is(err, ErrAgentUpdateRequired)) {
			return s.checkAgentCompatibility(ctx, id, session, force)
		}
		return info, tunnel, err
	}
	check := &agentCheck{done: make(chan struct{}), force: force}
	session.check = check
	session.checkMu.Unlock()

	// The attempt belongs to the session; every caller waits with its own budget.
	go func() {
		defer func() {
			// Background attempts must release waiters even when a dependency panics.
			if recover() != nil {
				check.info, check.tunnel, check.err = nil, nil, remenv.ErrEnvironmentUnavailable
				session.checked = false
			}
			session.checkMu.Lock()
			session.check = nil
			close(check.done)
			session.checkMu.Unlock()
		}()
		check.info, check.tunnel, check.err = s.runAgentCompatibility(context.WithoutCancel(ctx), id, session, force)
	}()
	return waitAgentCheck(ctx, session, check)
}

// Only overlapping checks share errors; subsequent calls can retry immediately.
func waitAgentCheck(ctx context.Context, session *agentSession, check *agentCheck) (*version.Info, *edge.AgentTunnel, error) {
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-session.ctx.Done():
		return nil, nil, session.ctx.Err()
	case <-check.done:
		return check.info, check.tunnel, check.err
	}
}

func (s *EnvironmentService) runAgentCompatibility(ctx context.Context, id string, session *agentSession, force bool) (*version.Info, *edge.AgentTunnel, error) {
	if err := session.ctx.Err(); err != nil {
		return nil, nil, err
	}
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(session.ctx, cancel)
	defer stop()
	env, err := s.GetEnvironmentByID(checkCtx, id)
	if err != nil {
		return nil, nil, err
	}
	keyID := ""
	if env.ApiKeyID != nil {
		keyID = *env.ApiKeyID
	}
	if !env.Enabled || env.AccessToken == nil || *env.AccessToken != session.token || env.ApiUrl != session.endpoint || keyID != session.keyID {
		return nil, nil, ErrInvalidEnvironmentAccessToken
	}
	var tunnel *edge.AgentTunnel
	if env.IsEdge {
		var ok bool
		tunnel, ok = edge.RequestTunnelAndWait(checkCtx, id, edge.DefaultTunnelDemandTTL, edge.DefaultTunnelAcquireTimeout()).Get()
		if !ok {
			return nil, nil, remenv.ErrEnvironmentUnavailable
		}
		checkCtx = edge.WithSessionTunnel(checkCtx, tunnel)
	}
	if !force && session.checked && session.verdictTunnel == tunnel {
		return session.info, tunnel, session.verdict
	}
	session.checked = false

	var info version.Info
	if err := s.agentProbeInternal(checkCtx, id, http.MethodGet, "/api/app-version", &info); err != nil {
		return nil, nil, s.agentCompatibilityFailure(checkCtx, env, session, err)
	}
	if !env.IsEdge {
		// The public version route proves compatibility, not possession of the current token.
		if err := s.agentProbeInternal(checkCtx, id, http.MethodHead, "/api/environments/0/system/health", nil); err != nil {
			return nil, nil, s.agentCompatibilityFailure(checkCtx, env, session, err)
		}
	}
	compatible := contract.AgentCompatible(info.AgentContractVersion, info.AgentContractFingerprint)
	status := string(EnvironmentStatusOnline)
	if !compatible {
		status = string(EnvironmentStatusUpdateRequired)
	}
	if err := checkCtx.Err(); err != nil {
		return nil, nil, err
	}
	now := time.Now()
	// The registration revision also fences an endpoint or token changed away and back during the probe.
	outcome, err := s.writeHostStatusInternal(checkCtx, hostStatusWrite{
		Transition: statusCompatibilityResult, ID: id,
		Scope: func(q *gorm.DB) *gorm.DB {
			return q.Where(map[string]any{"access_token": session.token, "api_url": session.endpoint, "api_key_id": env.ApiKeyID, "credential_revision": env.CredentialRevision})
		},
		Updates: map[string]any{"status": status, "last_seen": &now, "updated_at": &now},
	})
	if err != nil {
		return nil, nil, err
	}
	if outcome == hostStatusNoop {
		return nil, nil, ErrInvalidEnvironmentAccessToken
	}
	// Every authenticated online write passes here (health job, manual test, Edge heartbeat), so an
	// agent seen coming back by any of them gets the synced settings again.
	if compatible && env.Status != status {
		s.notifyAgentOnline(checkCtx, id)
	}
	s.agentRuntime.mu.Lock()
	if s.agentRuntime.reports == nil {
		s.agentRuntime.reports = make(map[string]agentReport)
	}
	s.agentRuntime.reports[id] = agentReport{report: environmenttypes.AgentReport{Version: info, ReportedAt: now}}
	s.agentRuntime.mu.Unlock()
	s.NotifyRuntimeStateChanged()
	session.info = &info
	session.verdictTunnel = tunnel
	session.checked = true
	session.verdict = nil
	if !compatible {
		session.verdict = ErrAgentUpdateRequired
	}
	return &info, tunnel, session.verdict
}

// Credential rejection belongs only to the session that made the probe.
// agentProbeInternal keeps each compatibility probe within the shared HTTP
// client timeout; proxied agent work runs on the longer proxy deadline.
func (s *EnvironmentService) agentProbeInternal(ctx context.Context, id, method, path string, out any) error {
	if s.httpClient != nil && s.httpClient.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.httpClient.Timeout)
		defer cancel()
	}
	return s.ProxyJSONRequest(ctx, id, method, path, nil, out)
}

func (s *EnvironmentService) agentCompatibilityFailure(ctx context.Context, env *Environment, session *agentSession, err error) error {
	var status *remenv.StatusError
	if env.IsEdge || !errors.As(err, &status) || (status.StatusCode != http.StatusUnauthorized && status.StatusCode != http.StatusForbidden) {
		return err
	}
	outcome, writeErr := s.writeHostStatusInternal(ctx, hostStatusWrite{
		Transition: statusCredentialRejected, ID: env.ID,
		Scope: func(q *gorm.DB) *gorm.DB {
			return q.Where(map[string]any{"access_token": session.token, "api_url": session.endpoint, "api_key_id": env.ApiKeyID, "credential_revision": env.CredentialRevision, "enabled": true})
		},
		Updates: map[string]any{"status": string(EnvironmentStatusTokenRejected), "updated_at": time.Now()},
	})
	if writeErr != nil {
		return errors.Join(err, writeErr)
	}
	if outcome == hostStatusNoop {
		return ErrInvalidEnvironmentAccessToken
	}
	s.NotifyRuntimeStateChanged()
	return errors.Join(remenv.ErrAgentInvalidToken, err)
}

// ResolveEdgeSessionKey rechecks the token at registration, including cached-token misses.
func (s *EnvironmentService) ResolveEdgeSessionKey(ctx context.Context, id, token string) (string, error) {
	env, err := s.GetEnvironmentByID(ctx, id)
	if err != nil {
		return "", err
	}
	if !env.Enabled || !env.IsEdge || env.AccessToken == nil || *env.AccessToken != token || env.ApiKeyID == nil {
		return "", ErrInvalidEnvironmentAccessToken
	}
	return *env.ApiKeyID, nil
}

// A stale request rejects without disconnecting a freshly registered current tunnel.
func (s *EnvironmentService) edgeSessionCurrent(ctx context.Context, tunnel *edge.AgentTunnel) (bool, error) {
	env, err := s.GetEnvironmentByID(ctx, tunnel.EnvironmentID)
	if errors.Is(err, ErrEnvironmentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return env.Enabled && env.IsEdge && env.ApiKeyID != nil && *env.ApiKeyID == tunnel.APIKeyID && env.AccessToken != nil && edge.AgentTokenHash(*env.AccessToken) == tunnel.TokenHash, nil
}

func (s *EnvironmentService) revokeAgentSessions(id string) {
	s.revokeAgentSessionsInternal(id, false)
}

// Rotation keeps the last report for display, never as an admission verdict.
func (s *EnvironmentService) revokeAgentSessionsInternal(id string, keepReport bool) {
	s.agentRuntime.mu.Lock()
	if session := s.agentRuntime.sessions[id]; session != nil {
		session.cancel()
		delete(s.agentRuntime.sessions, id)
	}
	if !keepReport {
		delete(s.agentRuntime.reports, id)
	}
	s.agentRuntime.mu.Unlock()
	if tunnel, ok := edge.GetRegistry().Get(id).Get(); ok {
		_ = tunnel.CloseWithReason("agent credential revoked")
		edge.GetRegistry().Unregister(id)
	}
	edge.ForgetPollState(id)
	s.ForgetSyncState(id)
}

// ModuleReason uses the same credential and compatibility boundary as dispatch.
func (s *EnvironmentService) ModuleReason(ctx context.Context, env string, id features.ID) string {
	if env == "0" {
		return ""
	}
	row, err := s.GetEnvironmentByID(ctx, env)
	if err != nil {
		return "agent.unavailable"
	}
	requestCtx, finish, err := s.AgentAccess(ctx, env, row.AccessToken, "GET", "/api/environments/0/modules/"+string(id))
	if err != nil {
		_, reason := remenv.AgentAccessFailure(err)
		return reason
	}
	defer finish()
	if requestCtx.Err() != nil {
		return "agent.unavailable"
	}
	return ""
}
