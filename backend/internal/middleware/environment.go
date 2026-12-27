// Source: getarcaneapp/arcane/backend/internal/middleware/environment.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; single-host upgrade routes are hub-owned before dispatch; functional cut: removed GitOps, saved Git repositories and Swarm; validate original WebSocket client origin before forwarding credentials; enforce hub restore-point authority and lifecycle response contracts.; M12 backup upload requires both upload and backup permission before forwarding; M12 backup target set receiver is hub-only and never proxied; notification and Auto Heal contracts and delivery for #296; M14 container and host operation contracts; bounded typed agent refusal classification.; hub-owned one-shot restart wiring; M14 shell acceptance before remote upgrade; caller request restored after fenced forwarding; ordinary inventory reads time-bounded; M15 simple-user rights and identity contracts; M16 bind mounts and backup completion; M17 runtime history and personal preferences; M18 live scheduling, policy and contract foundation; optional-module foundation (#472); M29 runtime proxy identity header.

package middleware

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"github.com/florianfinn/docklet-next/backend/internal/access"
	containertypes "github.com/florianfinn/docklet-next/types/container"
	"github.com/florianfinn/docklet-next/types/features"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	"github.com/florianfinn/docklet-next/types/vulnerability"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/florianfinn/docklet-next/types/container"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
	"github.com/labstack/echo/v5"
	"github.com/samber/mo"
	"go.getarcane.app/kit/pkg"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/containershell"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/hoststate"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/ws"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/httpx"
)

const (
	apiEnvironmentsPrefix  = "/api/environments/"
	environmentsPathMarker = "/environments/"

	// proxyTimeout is intentionally generous because some proxied operations
	// (e.g., image pulls with progress streaming) can take multiple minutes.
	proxyTimeout = 30 * time.Minute

	maxProxiedWorkspaceManifestBytes = 1024 * 1024
)

// maxProxiedWorkspaceBytes is the largest workspace request any host accepts by default; the host
// applies its configured limit. Variable so tests can lower it.
var maxProxiedWorkspaceBytes int64 = 1<<30 + 1<<20

// managementEndpointSet contains paths handled locally and never proxied to remote environments.
var managementEndpointSet = map[string]struct{}{
	"/test":            {},
	"/heartbeat":       {},
	"/sync-registries": {},
	"/sync":            {},
	"/deployment":      {},
	"/agent/pair":      {},
	"/version":         {},
	"/settings":        {},
	"/job-schedules":   {},
	"/jobs":            {},
}

// EnvResolver resolves an environment ID to its connection details.
// Returns: apiURL, accessToken, enabled, error
type EnvResolver func(ctx context.Context, id string) (string, *string, bool, error)

// AuthValidator validates authentication for a request and resolves the
// caller's effective permission set. The boolean result reports whether the
// request is authenticated; the permission set is used to authorize proxied
// requests against the target environment. Sudo permission sets (internal
// agent proxies) bypass authorization. The resolved user is returned so
// per-user context (e.g. the icon catalog preference) can travel with the
// proxied request; it is nil for callers that are not a user (environment
// bootstrap keys).
type AuthValidator func(ctx context.Context, c *echo.Context) (*authz.PermissionSet, *usertypes.Actor, bool)

// EnvironmentMiddleware proxies requests for remote environments to their respective agents.
type EnvironmentMiddleware struct {
	moduleEnabled func(context.Context, features.ID) bool
	shellSessions *containershell.Registry
	localID       string
	paramName     string
	resolver      EnvResolver
	authValidator AuthValidator
	httpClient    *http.Client
	registry      *edge.TunnelRegistry
	matcher       *authz.PermissionMatcher
	// checkOrigin shares the local WebSocket origin and credential policy.
	checkOrigin                func(*http.Request) bool
	proxyIdentityHeader        string
	proxyIdentityHeaderFunc    func() string
	policyCleanup              func(context.Context, string, string) error
	originOverlay              func(context.Context, string, []byte) ([]byte, error)
	snapshots                  *hoststate.Store
	inventoryPending           func(context.Context, string) (bool, error)
	agentAccess                remenv.AgentAccessCheck
	pointHolds                 PointHoldReader
	pointAccess                PointAccessReader
	vulnerabilityEnabled       func(context.Context) bool
	vulnerabilityIgnoreUnfixed func() bool
}

// NewEnvProxyMiddlewareWithParamAndRegistry creates middleware with an injected tunnel registry.
func NewEnvProxyMiddlewareWithParamAndRegistry(
	localID,
	paramName string,
	resolver EnvResolver,
	authValidator AuthValidator,
	matcher *authz.PermissionMatcher,
	registry *edge.TunnelRegistry,
	checkOrigin func(*http.Request) bool,
	options ...EnvironmentProxySecurity,
) echo.MiddlewareFunc {
	if registry == nil {
		registry = edge.NewTunnelRegistry()
	}

	m := &EnvironmentMiddleware{
		localID:       localID,
		paramName:     paramName,
		resolver:      resolver,
		authValidator: authValidator,
		httpClient:    &http.Client{Timeout: proxyTimeout},
		registry:      registry,
		matcher:       matcher,
		checkOrigin:   checkOrigin,
	}
	if len(options) > 0 {
		m.proxyIdentityHeader = options[0].ProxyIdentityHeader
		m.proxyIdentityHeaderFunc = options[0].ProxyIdentityHeaderFunc
		m.agentAccess = options[0].AgentAccess
		m.moduleEnabled = options[0].ModuleEnabled
		m.shellSessions = options[0].ShellSessions
		m.vulnerabilityEnabled = options[0].VulnerabilityEnabled
		m.vulnerabilityIgnoreUnfixed = options[0].VulnerabilityIgnoreUnfixed
		m.pointHolds = options[0].PointHolds
		m.pointAccess = options[0].PointAccess
		m.originOverlay = options[0].OriginOverlay
		m.policyCleanup = options[0].PolicyCleanup
		m.snapshots = options[0].Snapshots
		m.inventoryPending = options[0].InventoryPending
		if options[0].HTTPClient != nil {
			m.httpClient = options[0].HTTPClient
		}
	}
	m.httpClient = httpx.WithoutRedirects(m.httpClient)

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			return m.Handle(c, next)
		}
	}
}

// Handle is the main middleware handler.
func (m *EnvironmentMiddleware) Handle(c *echo.Context, next echo.HandlerFunc) error {
	envID := m.extractEnvironmentID(c)
	if err := validateProxiedVolumeEntry(c.Request()); err != nil {
		var problem interface{ GetStatus() int }
		if errors.As(err, &problem) {
			return c.JSON(problem.GetStatus(), err)
		}
		return err
	}
	module, isModule := features.ForPath(c.Request().URL.Path)
	isVulnerability := isVulnerabilityRequest(c)
	// Refusals answer in the shape declared for the operation the hub router matched.
	vulnerabilityShape := isVulnerability || isVulnerabilityOperation(c)
	// Local vulnerability requests keep the Huma order: auth, permission, then the feature veto.
	if envID == "" || envID == m.localID || (!isModule && !isVulnerability && !m.hasResourcePath(c, envID)) {
		return next(c)
	}

	// SECURITY: Validate authentication BEFORE proxying to remote environments.
	var perms *authz.PermissionSet
	var user *usertypes.Actor
	if m.authValidator != nil {
		ps, u, ok := m.authValidator(c.Request().Context(), c)
		if !ok {
			if code, ok := c.Get("accessAuthError").(string); ok {
				return genericProblem(c, accessAuthStatusInternal(code), code)
			}
			if vulnerabilityShape {
				return genericProblem(c, http.StatusUnauthorized, "Authentication required to access remote environments")
			}
			return c.JSON(http.StatusUnauthorized, map[string]any{
				"success": false,
				"data":    map[string]any{"error": "Authentication required to access remote environments"},
			})
		}
		perms, user = ps, u
		c.Set("pointHostAdmin", ps.IsGlobalAdmin())
	}
	if access.FromPermissions(perms).IsUser() {
		op, env, params := access.Match(c.Request().Method, c.Request().URL.Path)
		if m.matcher != nil {
			if matched := m.matcher.LookupOperation(c.Request().Method, m.buildResourceSuffix(c.Request().URL.Path, envID)); matched != "" {
				op = matched
			}
		}
		if op == "deploy-project" {
			if body, err := readAccessBody(c); err == nil {
				params.Body = body
			} else {
				return genericProblem(c, 400, "Invalid deployment options")
			}
		}
		if op == "list-projects" {
			body, err := access.ProjectList(c.Request().Context(), access.FromPermissions(perms), env, c.QueryParams())
			if err != nil {
				return genericProblem(c, 503, "access.unavailable")
			}
			return c.JSON(200, body)
		}
		if d := access.Decide(c.Request().Context(), access.FromPermissions(perms), op, env, params); d != access.Allow {
			return genericProblem(c, d.Status(), string(d))
		}
		c.Set("simpleUserAuthorized", true)
	}
	// Always cleared first; only the hub's own access decision sets it.
	c.Request().Header.Del(HeaderPeerNamesHidden)
	if access.FromPermissions(perms).IsUser() {
		c.Request().Header.Set(HeaderPeerNamesHidden, "1")
	}
	c.Request().Header.Del(HeaderVulnerabilitiesHidden)
	if perms != nil && !perms.Allows(authz.PermVulnsRead, envID) {
		c.Request().Header.Set(HeaderVulnerabilitiesHidden, "1")
	}
	if isModule {
		// Cleanup is management, available only while off; the receiver checks idle state.
		cleanup := c.Path() == "/api/environments/:id/modules/:module/data" && c.Request().Method == "DELETE" && m.buildResourceSuffix(c.Request().URL.Path, envID) == "/modules/"+string(module.ID)+"/data"
		if !cleanup && (m.moduleEnabled == nil || !m.moduleEnabled(c.Request().Context(), module.ID)) {
			return APINotFound(c)
		}
	}
	if isVulnerability {
		if m.proxyPermissionDenied(c, perms, envID) {
			return genericProblem(c, http.StatusForbidden, "permission denied")
		}
		if m.vulnerabilityEnabled != nil && !m.vulnerabilityEnabled(c.Request().Context()) {
			return vulnerabilityProblem(c, vulnerability.Fail("feature-disabled", 403))
		}
	}

	// Check client authority before Edge forwarding injects server-side agent tokens.
	if httpx.IsWebSocketUpgradeRequest(c.Request()) && (m.checkOrigin == nil || !m.checkOrigin(c.Request())) {
		if vulnerabilityShape {
			return genericProblem(c, http.StatusForbidden, "websocket origin not allowed")
		}
		return echo.NewHTTPError(http.StatusForbidden, "websocket origin not allowed")
	}

	m.setIconCatalogHeaderInternal(c, user)
	m.setUpdateInitiatorHeadersInternal(c, user)

	apiURL, accessToken, enabled, err := m.resolver(c.Request().Context(), envID)
	if err != nil || apiURL == "" {
		if vulnerabilityShape {
			return genericProblem(c, http.StatusNotFound, "Environment not found")
		}
		return c.JSON(http.StatusNotFound, map[string]any{
			"success": false,
			"data":    map[string]any{"error": "Environment not found"},
		})
	}

	// SECURITY: Enforce the caller's per-environment permission BEFORE proxying.
	// Remote agents run with a sudo permission set and perform no authorization
	// of their own, so authorization for proxied requests must happen here,
	// mirroring the per-operation RequirePermission checks used for the local
	// environment.
	suffix := m.buildResourceSuffix(c.Request().URL.Path, envID)
	// The scan policy follows the route the agent serves, which ends at a decoded "?" or "#".
	scanSuffix := suffix
	if i := strings.IndexAny(scanSuffix, "?#"); i >= 0 {
		scanSuffix = scanSuffix[:i]
	}
	// Only installed-image scans carry the hub's unfixed policy; candidate scans are always unfiltered.
	if isVulnerability && c.Request().Method == http.MethodPost && strings.HasSuffix(scanSuffix, "/scan") && !strings.HasSuffix(scanSuffix, "/candidates/scan") && m.vulnerabilityIgnoreUnfixed != nil {
		if handled, err := m.canonicalizeVulnerabilityScan(c); handled {
			return err
		}
	}
	if strings.HasPrefix(suffix, "/updater/") && (strings.Contains(suffix, "/restore-points") || strings.HasSuffix(suffix, "/baseline") || strings.HasSuffix(suffix, "/update-eligibility")) {
		host := strings.HasPrefix(suffix, "/updater/restore-points")
		grants := []string{authz.PermProjectsRead, authz.PermImageUpdatesRead}
		if c.Request().Method == http.MethodDelete {
			grants = []string{authz.PermImageUpdatesCheck, authz.PermImagesPull, authz.PermActivitiesRead, authz.PermProjectsDeploy, authz.PermProjectsUpdate}
		}
		if host {
			if perms == nil || !perms.IsGlobalAdmin() {
				if vulnerabilityShape {
					return genericProblem(c, http.StatusForbidden, "Host administrator required")
				}
				return echo.NewHTTPError(http.StatusForbidden, "Host administrator required")
			}
			grants = []string{authz.PermImageUpdatesRead}
		}
		for _, grant := range grants {
			if perms == nil || !perms.Allows(grant, envID) {
				if vulnerabilityShape {
					return genericProblem(c, http.StatusForbidden, "Restore point grants required")
				}
				return echo.NewHTTPError(http.StatusForbidden, "Restore point grants required")
			}
		}
	}
	if m.proxyPermissionDenied(c, perms, envID) {
		if vulnerabilityShape {
			return genericProblem(c, http.StatusForbidden, "permission denied")
		}
		return c.JSON(http.StatusForbidden, map[string]any{
			"success": false,
			"data":    map[string]any{"error": "You don't have permission to perform this action on this environment"},
		})
	}

	if strings.HasPrefix(suffix, "/ws/containers/") && strings.HasSuffix(suffix, "/terminal") && m.shellSessions != nil {
		parts := strings.Split(strings.Trim(suffix, "/"), "/")
		ctx, handle, err := m.shellSessions.Accept(c.Request().Context(), c.QueryParams(), user, envID, parts[2], httpx.IsWebSocketUpgradeRequest(c.Request()))
		if err != nil {
			if problem, ok := err.(*containertypes.Problem); ok {
				return c.JSON(problem.Status, problem)
			}
			return c.NoContent(http.StatusServiceUnavailable)
		}
		if handle != nil {
			defer handle.Release()
		}
		c.SetRequest(c.Request().WithContext(ctx))
	}

	if list, point := pointRoute(suffix); (list || point != "") && !perms.IsGlobalAdmin() {
		parts := strings.Split(strings.Trim(suffix, "/"), "/")
		if m.pointAccess == nil {
			if vulnerabilityShape {
				return genericProblem(c, http.StatusServiceUnavailable, "restore point access unavailable")
			}
			return pointFailure(c, "update.check-unavailable", 503)
		}
		if err := m.pointAccess(c.Request().Context(), envID, parts[2], point); err != nil {
			if vulnerabilityShape {
				return genericProblem(c, http.StatusServiceUnavailable, "restore point access unavailable")
			}
			problem := imageDTO.Neutral(err, "update.check-unavailable", 503)
			return c.JSON(problem.Status, problem)
		}
	}
	if c.Request().Method == http.MethodDelete {
		_, point := pointRoute(suffix)
		if point != "" {
			// This advisory read is outside runtime locks and remote I/O.
			if handled, err := m.checkPointDelete(c, envID, point); handled {
				return err
			}
		}
	}

	if err := InlineImageCredentials(c.Request().URL.Path, c.Request().Header, c.QueryParams()); err != nil {
		if vulnerabilityShape {
			return genericProblem(c, http.StatusBadRequest, "inline registry credentials are not allowed")
		}
		problem := imageDTO.Neutral(err, "registry.inline-credentials-not-allowed", 400)
		return c.JSON(problem.Status, problem)
	}
	if err := checkImageUpgrade(c); err != nil {
		if vulnerabilityShape {
			return genericProblem(c, http.StatusBadRequest, "invalid image target")
		}
		problem := imageDTO.Neutral(err, "update.invalid-target", 400)
		return c.JSON(problem.Status, problem)
	}
	return m.inventoryRead(c, envID, func() error {
		if !enabled {
			if vulnerabilityShape {
				return vulnerabilityProblem(c, vulnerability.Fail("agent.unavailable", 502))
			}
			return c.JSON(http.StatusBadRequest, map[string]any{"success": false, "code": "agent.unavailable"})
		}
		return m.forwardInventoryRequest(c, envID, apiURL, accessToken)
	})
}

func (m *EnvironmentMiddleware) hasActiveEdgeTunnelInternal(envID string) bool {
	_, ok := m.getActiveEdgeTunnelInternal(envID).Get()
	return ok
}

func (m *EnvironmentMiddleware) forwardInventoryRequest(c *echo.Context, envID, apiURL string, accessToken *string) error {

	suffix := m.buildResourceSuffix(c.Request().URL.Path, envID)
	// Pending credentials retain snapshots without probing an unpaired agent.
	inventory := m.snapshots != nil && c.Request().Method == http.MethodGet && inventorySuffix(suffix, strings.Split(strings.Trim(suffix, "/"), "/"))
	defer boundInventoryRead(c, inventory)()
	if inventory && m.inventoryPending != nil {
		pending, err := m.inventoryPending(c.Request().Context(), envID)
		if err != nil || pending {
			return m.abortEdgeTunnelUnavailable(c)
		}
	}
	// Cached inventory answers immediately; cold reads allow bounded tunnel recovery.
	edgeInventory := inventory && isEdgeEnvironmentURLInternal(apiURL)
	if edgeInventory && !m.hasActiveEdgeTunnelInternal(envID) && !m.recoverInventoryTunnel(c, envID, suffix) {
		return m.abortEdgeTunnelUnavailable(c)
	}
	if m.agentAccess != nil {
		ctx, cancel, err := m.agentAccess(c.Request().Context(), envID, accessToken, c.Request().Method, m.buildProxyPath(c, envID))
		if err != nil {
			status, code := remenv.AgentAccessFailure(err)
			if isVulnerabilityOperation(c) {
				return vulnerabilityProblem(c, vulnerabilityAccessFailure(status, code))
			}
			return c.JSON(status, map[string]any{"success": false, "code": code})
		}
		defer forwardOnContext(c, ctx, cancel)()
	}
	isEdgeEnvironment := isEdgeEnvironmentURLInternal(apiURL)

	if handled, proxyActiveEdgeTunnelErr := m.proxyActiveEdgeTunnelInternal(c, envID, accessToken); handled {
		return proxyActiveEdgeTunnelErr
	}

	if isEdgeEnvironment {
		if !edgeInventory {
			if handled, proxyRecoveredEdgeTunnelErr := m.proxyRecoveredEdgeTunnelInternal(c, envID, accessToken); handled {
				return proxyRecoveredEdgeTunnelErr
			}
		}

		slog.WarnContext(c.Request().Context(), "No active edge tunnel for environment", "environmentId", envID)
		return m.abortEdgeTunnelUnavailable(c)
	}

	target := m.buildTargetURL(c, envID, apiURL)

	if httpx.IsWebSocketUpgradeRequest(c.Request()) {
		return m.proxyWebSocket(c, target, accessToken, envID)
	}
	return m.proxyHTTP(c, target, accessToken)
}

// setIconCatalogHeaderInternal stamps the authenticated user's icon catalog
// preference onto the outgoing proxied request. Remote agents authenticate the
// proxy as a synthetic user with no preferences, so without this every remote
// environment resolves icons against the default catalog.
//
// SECURITY: the header is always cleared first, so a browser-supplied value
// never rides through; only the server-resolved preference is forwarded.
func (m *EnvironmentMiddleware) setIconCatalogHeaderInternal(c *echo.Context, user *usertypes.Actor) {
	c.Request().Header.Del(HeaderIconCatalog)
	if user == nil || user.Preferences.IconCatalog == nil || *user.Preferences.IconCatalog == "" {
		return
	}
	c.Request().Header.Set(HeaderIconCatalog, *user.Preferences.IconCatalog)
}

func (m *EnvironmentMiddleware) setUpdateInitiatorHeadersInternal(c *echo.Context, user *usertypes.Actor) {
	headers := c.Request().Header
	headers.Del(HeaderUpdateInitiatorID)
	headers.Del(HeaderUpdateInitiatorName)
	headers.Del(HeaderUpdateInitiatorDisplayName)
	updatePath := strings.Contains(c.Request().URL.Path, "/containers/") && strings.HasSuffix(c.Request().URL.Path, "/update")
	if c.Request().Method != http.MethodPost || !updatePath {
		return
	}
	if user == nil || user.ID == "" {
		return
	}
	headers.Set(HeaderUpdateInitiatorID, user.ID)
	headers.Set(HeaderUpdateInitiatorName, user.Username)
	if user.DisplayName != nil {
		headers.Set(HeaderUpdateInitiatorDisplayName, *user.DisplayName)
	}
}

// proxyPermissionDenied reports whether the caller lacks permission to perform
// the proxied request against environment envID. It mirrors the per-operation
// RequirePermission checks enforced for the local environment: the permission
// required for the (method, path) is looked up in the matcher and evaluated
// against the caller's permission set for the target environment.
//
// Sudo callers bypass the check. Requests whose (method, path) has no known
// permission mapping are denied (default-deny), so a newly added proxied route
// cannot silently bypass authorization before it is mapped.
func (m *EnvironmentMiddleware) proxyPermissionDenied(c *echo.Context, ps *authz.PermissionSet, envID string) (denied bool) {
	if authorized, _ := c.Get("simpleUserAuthorized").(bool); !authorized {
		if d := echoAccessDecision(c, ps); d != access.Allow {
			return true
		}
	}
	if m.matcher == nil {
		return false
	}
	if ps != nil && ps.Sudo {
		return false
	}

	method := c.Request().Method
	suffix := m.buildResourceSuffix(c.Request().URL.Path, envID)
	if kind, ok := uploadSessionKindInternal(method, suffix); ok {
		// Upload-session routes derive their permission from the {kind} path
		// segment, so they carry no static mapping in the matcher; resolve the
		// kind here and fail closed on unknown kinds.
		perm, known := authz.UploadKindPermission(kind)
		if !known || !ps.Allows(perm, envID) {
			slog.DebugContext(c.Request().Context(), "Denying proxied upload session request: permission denied",
				"method", method, "path", suffix, "kind", kind, "environmentId", envID)
			return true
		}
		return false
	}
	perm, ok := m.matcher.Lookup(method, suffix).Get()
	if !ok {
		slog.WarnContext(c.Request().Context(), "Denying proxied request with no known permission mapping",
			"method", method, "path", suffix, "environmentId", envID)
		return true
	}
	if perm == "" {
		// Explicitly public proxied route (e.g. public settings): allowed for
		// any authenticated caller, matching local enforcement.
		return false
	}

	scopeEnvID := kit.Ternary(authz.IsEnvScoped(perm), envID, "")
	if !ps.Allows(perm, scopeEnvID) {
		slog.DebugContext(c.Request().Context(), "Denying proxied request: permission denied",
			"method", method, "path", suffix, "permission", perm, "environmentId", envID)
		return true
	}
	var required []string
	var err error
	if isVolumeWorkspaceUpdateRequestInternal(method, suffix) {
		required, err = proxiedVolumeWorkspacePermissionsInternal(c.Request())
		defer func() {
			if denied {
				_ = c.Request().Body.Close()
			}
		}()
	}
	if err != nil {
		slog.DebugContext(c.Request().Context(), "Denying proxied request with invalid body",
			"path", suffix, "environmentId", envID, "error", err)
		return true
	}
	if method == http.MethodPost {
		parts := strings.Split(strings.Trim(suffix, "/"), "/")
		if len(parts) == 4 && parts[0] == "volumes" && parts[2] == "backups" && parts[3] == "upload" {
			required = append(required, authz.PermVolumesBackup)
		}
	}
	required = withContainerResourceSortPermissionsInternal(required, c.Request(), method, suffix)
	for _, operationPermission := range required {
		if !ps.Allows(operationPermission, envID) {
			slog.DebugContext(c.Request().Context(), "Denying proxied request: body-derived permission denied",
				"path", suffix, "permission", operationPermission, "environmentId", envID)
			return true
		}
	}
	return false
}

// uploadSessionKindInternal extracts the upload kind from the exact
// upload-session route shapes: POST /uploads/{kind}, GET or DELETE
// /uploads/{kind}/{uploadId}, and PUT /uploads/{kind}/{uploadId}/chunks/{n}.
func uploadSessionKindInternal(method, suffix string) (string, bool) {
	segments := strings.Split(strings.Trim(suffix, "/"), "/")
	if len(segments) < 2 || segments[0] != "uploads" || segments[1] == "" {
		return "", false
	}
	switch {
	case len(segments) == 2 && method == http.MethodPost:
		return segments[1], true
	case len(segments) == 3 && (method == http.MethodGet || method == http.MethodDelete):
		return segments[1], true
	case len(segments) == 5 && method == http.MethodPut && segments[3] == "chunks":
		return segments[1], true
	}
	return "", false
}

func isVolumeWorkspaceUpdateRequestInternal(method, suffix string) bool {
	if method != http.MethodPut {
		return false
	}
	segments := strings.Split(strings.Trim(suffix, "/"), "/")
	return len(segments) == 3 && segments[0] == "volumes" && segments[1] != "" && segments[2] == "workspace"
}

func proxiedVolumeWorkspacePermissionsInternal(request *http.Request) ([]string, error) {
	if request == nil || request.Body == nil {
		return nil, errors.New("missing multipart request body")
	}
	mediaType, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, errors.New("invalid multipart content type")
	}

	originalBody := http.MaxBytesReader(nil, request.Body, maxProxiedWorkspaceBytes)
	// System temp scratch for the multipart replay buffer: no acfs root exists for it.
	captured, err := os.CreateTemp("", "arcane-volume-workspace-manifest-*")
	if err != nil {
		return nil, fmt.Errorf("create workspace manifest buffer: %w", err)
	}
	// Uploaded files can be confidential. Without a name the buffer disappears with the request,
	// also after a refusal, a disconnect or a crash.
	if err := os.Remove(captured.Name()); err != nil {
		_ = captured.Close()
		return nil, fmt.Errorf("detach workspace manifest buffer: %w", err)
	}
	defer func() {
		_, _ = captured.Seek(0, io.SeekStart)
		request.Body = &proxiedReplayBodyInternal{
			Reader:   io.MultiReader(captured, originalBody),
			captured: captured,
			original: originalBody,
		}
	}()

	reader := multipart.NewReader(io.TeeReader(originalBody, captured), params["boundary"])
	for {
		part, nextErr := reader.NextPart()
		if nextErr != nil {
			return nil, fmt.Errorf("find workspace manifest part: %w", nextErr)
		}
		if part.FormName() != "manifest" || part.FileName() != "" {
			if closeErr := part.Close(); closeErr != nil {
				return nil, fmt.Errorf("skip multipart field before workspace manifest: %w", closeErr)
			}
			continue
		}
		manifestJSON, readErr := io.ReadAll(io.LimitReader(part, maxProxiedWorkspaceManifestBytes+1))
		closeErr := part.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read workspace manifest: %w", readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close workspace manifest part: %w", closeErr)
		}
		if len(manifestJSON) > maxProxiedWorkspaceManifestBytes {
			return nil, errors.New("workspace manifest is too large")
		}
		var manifest volume.WorkspaceUpdateManifest
		if unmarshalErr := json.Unmarshal(manifestJSON, &manifest); unmarshalErr != nil {
			return nil, fmt.Errorf("decode workspace manifest: %w", unmarshalErr)
		}
		required, valid := authz.VolumeWorkspaceRequiredPermissions(manifest.FileChanges)
		if !valid {
			return nil, errors.New("workspace manifest contains an unknown operation")
		}
		return required, nil
	}
}

// withContainerResourceSortPermissionsInternal adds containers:read for
// resource-sorted container lists, which collect per-container stats.
func withContainerResourceSortPermissionsInternal(required []string, request *http.Request, method, suffix string) []string {
	if request == nil || method != http.MethodGet || strings.Trim(suffix, "/") != "containers" {
		return required
	}
	if container.IsResourceSort(request.URL.Query().Get("sort")) {
		return append(required, authz.PermContainersRead)
	}
	return required
}

type proxiedReplayBodyInternal struct {
	io.Reader

	captured *os.File
	original io.ReadCloser
}

func (b *proxiedReplayBodyInternal) Close() error {
	capturedErr := b.captured.Close()
	originalErr := b.original.Close()
	return errors.Join(capturedErr, originalErr)
}

func (m *EnvironmentMiddleware) proxyActiveEdgeTunnelInternal(c *echo.Context, envID string, accessToken *string) (bool, error) {
	tunnel, ok := m.getActiveEdgeTunnelInternal(envID).Get()
	if !ok {
		return false, nil
	}

	slog.DebugContext(c.Request().Context(), "Routing request through edge tunnel", "environmentId", envID, "path", c.Request().URL.Path)
	if err := edge.RequireSessionKey(c.Request().Context(), tunnel); err != nil {
		return true, m.abortEdgeTunnelUnavailable(c)
	}
	m.setProxyContextHeadersInternal(c, accessToken)
	return true, m.proxyThroughTunnelInternal(c, tunnel, envID)
}

func (m *EnvironmentMiddleware) proxyRecoveredEdgeTunnelInternal(c *echo.Context, envID string, accessToken *string) (bool, error) {
	edge.TouchTunnelDemand(envID, edge.DefaultTunnelDemandTTL)

	tunnel, ok := m.waitForActiveEdgeTunnelInternal(c.Request().Context(), envID, edge.DefaultTunnelAcquireTimeout()).Get()
	if !ok {
		return false, nil
	}

	slog.InfoContext(c.Request().Context(), "Recovered edge tunnel during request", "environmentId", envID)
	if err := edge.RequireSessionKey(c.Request().Context(), tunnel); err != nil {
		return true, m.abortEdgeTunnelUnavailable(c)
	}
	m.setProxyContextHeadersInternal(c, accessToken)
	return true, m.proxyThroughTunnelInternal(c, tunnel, envID)
}

func (m *EnvironmentMiddleware) setProxyContextHeadersInternal(c *echo.Context, accessToken *string) {
	remenv.StripHubCredentials(c.Request().Header, m.identityHeaderInternal())
	if accessToken != nil && *accessToken != "" {
		c.Request().Header.Set(edge.HeaderAgentToken, *accessToken)
		c.Request().Header.Set(edge.HeaderAPIKey, *accessToken)
	}
}

func (m *EnvironmentMiddleware) proxyThroughTunnelInternal(c *echo.Context, tunnel *edge.AgentTunnel, envID string) error {
	proxyPath := m.buildProxyPath(c, envID)
	if isVulnerabilityRequest(c) {
		return m.proxyVulnerability(c, tunnel, envID)
	}
	if httpx.IsWebSocketUpgradeRequest(c.Request()) {
		return edge.ProxyWebSocketRequest(c, tunnel, proxyPath, m.checkOrigin)
	}
	if lifecycleProxyPath(c.Request().Method, m.buildResourceSuffix(c.Request().URL.Path, envID)) {
		return m.proxyLifecycleResponse(c, tunnel, envID)
	}
	if destroyedStack(c.Request().Method, m.buildResourceSuffix(c.Request().URL.Path, envID)) != "" {
		return m.proxyStackDestroy(c, tunnel, envID)
	}
	return edge.ProxyHTTPRequest(c, tunnel, proxyPath)
}

// hasResourcePath reports whether the request targets a proxiable resource path.
func (m *EnvironmentMiddleware) hasResourcePath(c *echo.Context, envID string) bool {
	suffix, ok := strings.CutPrefix(c.Request().URL.Path, apiEnvironmentsPrefix+envID)
	if !ok || len(suffix) <= 1 || suffix[0] != '/' {
		return false
	}
	if c.Request().Method == http.MethodPost && suffix == "/system/upgrade" || c.Request().Method == http.MethodGet && suffix == "/system/upgrade/check" {
		return false
	}
	return !isManagementPathInternal(c.Request().Method, suffix)
}

func isCentralVolumeBackupPolicyPathInternal(method, suffix string) bool {
	if method != http.MethodGet && method != http.MethodPut {
		return false
	}
	parts := strings.Split(strings.Trim(suffix, "/"), "/")
	return len(parts) == 3 && parts[0] == "volumes" && parts[1] != "" && parts[2] == "backup-policy"
}

// extractEnvironmentID gets the environment ID from the request.
func (m *EnvironmentMiddleware) extractEnvironmentID(c *echo.Context) string {
	requestPath := c.Request().URL.Path

	if !strings.Contains(requestPath, environmentsPathMarker) {
		return ""
	}

	if envID := c.Param(m.paramName); envID != "" {
		return envID
	}

	if _, rest, ok := strings.Cut(requestPath, environmentsPathMarker); ok {
		if envID, _, _ := strings.Cut(rest, "/"); envID != "" {
			return envID
		}
	}

	return ""
}

// buildResourceSuffix extracts the resource path after stripping the environment ID prefix.
func (m *EnvironmentMiddleware) buildResourceSuffix(requestPath, envID string) string {
	suffix, _ := strings.CutPrefix(requestPath, apiEnvironmentsPrefix+envID)
	if suffix != "" && suffix[0] != '/' {
		suffix = "/" + suffix
	}
	return suffix
}

// buildTargetURL constructs the full proxy target URL for a remote environment.
func (m *EnvironmentMiddleware) buildTargetURL(c *echo.Context, envID, apiURL string) string {
	req := c.Request()
	suffix := m.buildResourceSuffix(req.URL.Path, envID)
	target := strings.TrimRight(apiURL, "/") + path.Join(apiEnvironmentsPrefix, m.localID) + suffix
	if qs := req.URL.RawQuery; qs != "" {
		target += "?" + qs
	}
	return target
}

// buildProxyPath constructs the path sent through the edge tunnel.
func (m *EnvironmentMiddleware) buildProxyPath(c *echo.Context, envID string) string {
	return path.Join(apiEnvironmentsPrefix, m.localID) + m.buildResourceSuffix(c.Request().URL.Path, envID)
}

func isEdgeEnvironmentURLInternal(apiURL string) bool {
	normalized := strings.ToLower(strings.TrimSpace(apiURL))
	return strings.HasPrefix(normalized, "edge://")
}

func (m *EnvironmentMiddleware) getActiveEdgeTunnelInternal(envID string) mo.Option[*edge.AgentTunnel] {
	if m.registry == nil {
		return mo.None[*edge.AgentTunnel]()
	}

	tunnel, ok := m.registry.Get(envID).Get()
	if !ok || tunnel == nil || tunnel.Conn == nil || tunnel.Conn.IsClosed() {
		return mo.None[*edge.AgentTunnel]()
	}
	return mo.Some(tunnel)
}

func (m *EnvironmentMiddleware) waitForActiveEdgeTunnelInternal(ctx context.Context, envID string, timeout time.Duration) mo.Option[*edge.AgentTunnel] {
	if timeout <= 0 {
		return m.getActiveEdgeTunnelInternal(envID)
	}

	if tunnel, ok := m.getActiveEdgeTunnelInternal(envID).Get(); ok {
		return mo.Some(tunnel)
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(edge.DefaultTunnelAcquirePollEvery)
	defer ticker.Stop()

	for {
		select {
		case <-waitCtx.Done():
			return mo.None[*edge.AgentTunnel]()
		case <-ticker.C:
			if tunnel, ok := m.getActiveEdgeTunnelInternal(envID).Get(); ok {
				return mo.Some(tunnel)
			}
		}
	}
}

func (m *EnvironmentMiddleware) abortEdgeTunnelUnavailable(c *echo.Context) error {
	if isVulnerabilityOperation(c) {
		return vulnerabilityProblem(c, vulnerability.Fail("agent.unavailable", 502))
	}
	return c.JSON(http.StatusBadGateway, map[string]any{
		"success": false,
		"code":    "agent.unavailable",
		"data": map[string]any{
			"error": "Agent is not connected",
		},
	})
}

// proxyWebSocket handles WebSocket proxy requests.
func (m *EnvironmentMiddleware) proxyWebSocket(c *echo.Context, target string, accessToken *string, envID string) error {
	if isEdgeEnvironmentURLInternal(target) {
		slog.WarnContext(c.Request().Context(), "Refusing direct websocket proxy to edge environment without active tunnel", "environmentId", envID, "target", target)
		return m.abortEdgeTunnelUnavailable(c)
	}

	wsTarget := edge.HTTPToWebSocketURL(target)
	headers := edge.BuildWebSocketHeaders(c, accessToken)

	if err := ws.ProxyHTTP(c.Response(), c.Request(), wsTarget, headers, m.checkOrigin); err != nil {
		slog.ErrorContext(c.Request().Context(), "websocket proxy failed", "err", err)
	}
	return nil
}

// proxyHTTP handles standard HTTP proxy requests.
func (m *EnvironmentMiddleware) proxyHTTP(c *echo.Context, target string, accessToken *string) error {
	edge.CopyResponseHeaders(nil, c.Response().Header(), nil)
	if isEdgeEnvironmentURLInternal(target) {
		slog.WarnContext(c.Request().Context(), "Refusing direct HTTP proxy to edge environment without active tunnel", "target", target)
		return m.abortEdgeTunnelUnavailable(c)
	}

	req, err := m.createProxyRequest(c, target, accessToken)
	if err != nil {
		errMessage := "Failed to create proxy request: " + err.Error()
		if errors.Is(err, common.ErrEnvironmentInvalidProxyTarget) {
			errMessage = err.Error()
		}
		if isVulnerabilityOperation(c) {
			return vulnerabilityProblem(c, vulnerability.Fail("agent.unavailable", http.StatusBadGateway))
		}
		return c.JSON(http.StatusInternalServerError, map[string]any{
			"success": false,
			"data":    map[string]any{"error": errMessage},
		})
	}

	if req.Body != nil && req.Body != http.NoBody {
		if err := http.NewResponseController(c.Response()).EnableFullDuplex(); err != nil {
			slog.DebugContext(c.Request().Context(), "could not enable proxy full duplex", "error", err)
		}
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		if isVulnerabilityOperation(c) {
			return vulnerabilityProblem(c, vulnerability.Fail("agent.unavailable", 502))
		}
		return c.JSON(http.StatusBadGateway, map[string]any{
			"success": false,
			"code":    "agent.unavailable",
			"data":    map[string]any{"error": "Proxy request failed: " + err.Error()},
		})
	}
	defer func() { _ = resp.Body.Close() }()
	resp.Body = watchInventoryBody(c.Response(), resp.Body)
	if isVulnerabilityRequest(c) {
		return m.writeVulnerability(c, resp.StatusCode, resp.Header, resp.Body)
	}

	if list, _ := pointRoute(m.buildResourceSuffix(c.Request().URL.Path, c.Param(m.paramName))); list && c.Request().Method == http.MethodGet {
		return m.writePointList(c, c.Param(m.paramName), resp.StatusCode, resp.Header, resp.Body)
	}
	if lifecycleProxyPath(c.Request().Method, m.buildResourceSuffix(c.Request().URL.Path, c.Param(m.paramName))) {
		return m.writeLifecycleResponse(c, resp.StatusCode, resp.Header, resp.Body)
	}
	m.cleanupStack(c, resp.StatusCode)
	return m.writeProxyResponse(c, resp)
}

// identityHeaderInternal is the proxy identity header that forwarding strips before reaching an agent.
func (m *EnvironmentMiddleware) identityHeaderInternal() string {
	if m.proxyIdentityHeaderFunc != nil {
		return m.proxyIdentityHeaderFunc()
	}
	return m.proxyIdentityHeader
}
