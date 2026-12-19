// Source: docklet-next/docs/design/runtime-control.md
// Revision: 230a4a3cb92c59cc15e1f6767abd18f017e05ca4b83835524aa8c20e50a89e46
// Retrieved: 2026-10-19
// License: Apache-2.0
// Deviations: Bounded remote runtime implementation, active in production since #125. M60 #841: stable version defaults, explicit automatic version eligibility and regression evidence. M63 #871: preparation key only for agents at contract 34. M64 #533: drift confirmations, the parent warning and the unreadable .env reason only for agents at contract 35.

package activity

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/florianfinn/docklet-next/types/contract"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	updaterDTO "github.com/florianfinn/docklet-next/types/updater"
)

var ErrRuntimeTransport = errors.New("runtime outcome unavailable")

// RuntimeRemoteTarget is trusted registration/metadata, never dispatch JSON.
// AgentAccess still validates the current credential/compatibility/session on
// every request. Targets must meet the shared minimum agent contract.
type RuntimeRemoteTarget struct {
	EnvironmentID        string
	Endpoint             string
	Token                string
	Edge                 bool
	AgentContractVersion int
}
type RuntimeRemoteTransport interface {
	Execute(context.Context, activitytypes.RuntimeExecutionEnvelope) (activitytypes.RuntimeExecutionOutcome, error)
	Query(context.Context, activitytypes.RuntimeRunIdentity) (activitytypes.RuntimeExecutionOutcome, error)
	Cancel(context.Context, activitytypes.RuntimeCancellation) (activitytypes.RuntimeExecutionOutcome, error)
}

type RuntimeExecutionRefused struct{ Code activitytypes.Code }

func (e *RuntimeExecutionRefused) Error() string { return "runtime execution refused" }

type RuntimeSender struct {
	target RuntimeRemoteTarget
	access remenv.AgentAccessCheck
	client *http.Client
	// lifecycle serves update/restore target resolution only: the agent checks
	// every image at the registry first, which outlasts the shared client timeout.
	lifecycle *http.Client
	tunnels   *edge.TunnelRegistry
}

func NewRuntimeSender(target RuntimeRemoteTarget, access remenv.AgentAccessCheck, client *http.Client, tunnels *edge.TunnelRegistry) (*RuntimeSender, error) {
	if target.EnvironmentID == "" || target.EnvironmentID == "0" || target.Token == "" || access == nil || target.AgentContractVersion < contract.MinimumAgentVersion {
		return nil, remenv.ErrAgentUpdateRequired
	}
	if client == nil {
		client = &http.Client{}
	}
	copyClient := *client
	copyClient.Jar = nil
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if copyClient.Timeout <= 0 || copyClient.Timeout > 30*time.Minute {
		copyClient.Timeout = 30 * time.Minute
	}
	// Only the standard one-shot transport is supported; no caller retry wrapper.
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	standard, ok := transport.(*http.Transport)
	if !ok {
		return nil, ErrRuntimeTransport
	}
	copyClient.Transport = standard.Clone()
	copyClient.Transport.(*http.Transport).DisableKeepAlives = true

	if !target.Edge {
		u, err := url.Parse(target.Endpoint)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || (u.Path != "" && u.Path != "/") {
			return nil, ErrRuntimeTransport
		}
	}
	lifecycle := copyClient
	lifecycle.Timeout = 30 * time.Minute
	return &RuntimeSender{target: target, access: access, client: &copyClient, lifecycle: &lifecycle, tunnels: tunnels}, nil
}

type runtimeMinimumContractKey struct{}

// runtimeRebuildContract is the first agent contract that accepts the build deploy policy.
const runtimeRebuildContract = 31

// runtimeConfirmationContract is the first agent contract that accepts the M64 drift
// confirmations; earlier agents reject the unknown fields, so the hub refuses first.
const runtimeConfirmationContract = 35

func runtimeDriftConfirmation(deploy *projecttypes.DeployOptions, lifecycle *updaterDTO.LifecycleRequest) bool {
	if lifecycle != nil && lifecycle.DriftUnavailableAccepted != "" {
		return true
	}
	if deploy == nil {
		return false
	}
	if deploy.DriftUnavailableAccepted != "" {
		return true
	}
	for _, entry := range deploy.ImageDriftAccepted {
		if entry.RunningImageRefsDigest != "" {
			return true
		}
	}
	return false
}

func (s *RuntimeSender) Execute(ctx context.Context, envelope activitytypes.RuntimeExecutionEnvelope) (activitytypes.RuntimeExecutionOutcome, error) {
	if s.target.AgentContractVersion < activitytypes.RuntimePeerContractVersion && envelope.Options.AcknowledgedUncertainty != "" {
		return activitytypes.RuntimeExecutionOutcome{}, remenv.ErrAgentUpdateRequired
	}
	var lifecycle *updaterDTO.LifecycleRequest
	if envelope.Options.Lifecycle != nil {
		lifecycle = &envelope.Options.Lifecycle.Request
	}
	if s.target.AgentContractVersion < runtimeConfirmationContract && runtimeDriftConfirmation(envelope.Options.Deploy, lifecycle) {
		return activitytypes.RuntimeExecutionOutcome{}, remenv.ErrAgentUpdateRequired
	}
	body, err := json.Marshal(envelope, json.FormatNilSliceAsNull(true))
	if err != nil {
		return activitytypes.RuntimeExecutionOutcome{}, ErrRuntimeTransport
	}
	if deploy := envelope.Options.Deploy; deploy != nil && projects.NormalizePullPolicy(deploy.PullPolicy) == projects.DeployPullPolicyBuild {
		ctx = context.WithValue(ctx, runtimeMinimumContractKey{}, runtimeRebuildContract)
	}
	return s.request(ctx, http.MethodPost, "/api/environments/0/runtime-runs", "", body, envelope.Identity, true)
}
func (s *RuntimeSender) Query(ctx context.Context, id activitytypes.RuntimeRunIdentity) (activitytypes.RuntimeExecutionOutcome, error) {
	return s.request(ctx, http.MethodGet, "/api/environments/0/runtime-runs/"+url.PathEscape(id.RunID), activitytypes.RuntimeIdentityQuery(id), nil, id, false)
}
func (s *RuntimeSender) Cancel(ctx context.Context, cancel activitytypes.RuntimeCancellation) (activitytypes.RuntimeExecutionOutcome, error) {
	body, err := json.Marshal(cancel)
	if err != nil {
		return activitytypes.RuntimeExecutionOutcome{}, ErrRuntimeTransport
	}
	return s.request(ctx, http.MethodPost, "/api/environments/0/runtime-runs/"+url.PathEscape(cancel.Identity.RunID)+"/cancel", "", body, cancel.Identity, false)
}
func (s *RuntimeSender) request(ctx context.Context, method, path, query string, body []byte, id activitytypes.RuntimeRunIdentity, execute bool) (activitytypes.RuntimeExecutionOutcome, error) {
	empty := activitytypes.RuntimeExecutionOutcome{}
	if s == nil || !activitytypes.RuntimeIdentityValid(id) || len(body) > activitytypes.RuntimeMaxBodyBytes {
		return empty, ErrRuntimeTransport
	}
	status, response, err := s.roundTrip(ctx, false, method, path, query, body)
	if err != nil {
		return empty, err
	}
	if execute && status == 409 {
		var refusal activitytypes.RuntimeExecutionRefusal
		if activitytypes.DecodeRuntimeJSON(response, &refusal) == nil && refusal.Safe() {
			return empty, &RuntimeExecutionRefused{Code: refusal.Code}
		}
	}
	if status != 200 {
		return empty, ErrRuntimeTransport
	}
	var result activitytypes.RuntimeExecutionOutcome
	if activitytypes.DecodeRuntimeJSON(response, &result) != nil || activitytypes.ValidateRuntimeOutcome(result, id) != nil {
		return empty, ErrRuntimeTransport
	}
	return checkedRemoteLifecycle(result), nil
}

// Metadata requests use the identical authenticated one-shot transport and Edge
// ingress bounds, without granting an Execute refusal any broader authority.
func (s *RuntimeSender) roundTrip(ctx context.Context, lifecycle bool, method, path, query string, body []byte) (int, []byte, error) {
	if s == nil || len(body) > activitytypes.RuntimeMaxBodyBytes {
		return 0, nil, ErrRuntimeTransport
	}
	client := s.client
	if lifecycle {
		client = s.lifecycle
	}
	ctx, cancelBudget := context.WithTimeout(ctx, 30*time.Minute)
	defer cancelBudget()
	accessCtx, cleanup, err := s.access(ctx, s.target.EnvironmentID, &s.target.Token, method, path)
	if err != nil {
		return 0, nil, err
	}
	if cleanup == nil || accessCtx == nil {
		return 0, nil, ErrRuntimeTransport
	}
	defer cleanup()
	if accessCtx.Err() != nil {
		return 0, nil, ErrRuntimeTransport
	}
	if strings.HasSuffix(path, "/skip-health-wait") && !remenv.AgentAdmissionAllows(accessCtx, s.target.Endpoint, 30) {
		return 0, nil, remenv.ErrAgentUpdateRequired
	}
	// Rebuild and deploy needs an agent whose freshly admitted session reports contract 31 (#817).
	if minimum, _ := ctx.Value(runtimeMinimumContractKey{}).(int); minimum > 0 && !remenv.AgentAdmissionAllows(accessCtx, s.target.Endpoint, minimum) {
		return 0, nil, &RuntimeExecutionRefused{Code: activitytypes.CodeRebuildUnsupportedAgent}
	}
	headers := map[string]string{"Content-Type": "application/json", "Accept": "application/json", remenv.HeaderAgentToken: s.target.Token, activitytypes.RuntimeHubContractHeader: strconv.Itoa(contract.AgentHubVersion)}
	var status int
	var contentType string
	var response []byte
	if s.target.Edge {
		if s.tunnels == nil {
			return 0, nil, ErrRuntimeTransport
		}
		tunnel, ok := s.tunnels.Get(s.target.EnvironmentID).Get()
		if !ok || edge.RequireSessionKey(accessCtx, tunnel) != nil {
			if strings.HasSuffix(path, "/skip-health-wait") {
				return 0, nil, remenv.ErrAgentUpdateRequired
			}
			return 0, nil, ErrRuntimeTransport
		}
		command, ok := edge.RuntimeCommandName(method, path)
		if !ok {
			return 0, nil, ErrRuntimeTransport
		}
		result, err := edge.NewCommandClient().Execute(accessCtx, tunnel, &edge.CommandRequest{Command: command, Method: method, Path: path, Query: query, Headers: headers, Body: body})
		if err != nil || result == nil {
			return 0, nil, ErrRuntimeTransport
		}
		status, response = result.Status, result.Body
		for key, value := range result.Headers {
			if strings.EqualFold(key, "Content-Type") {
				contentType = value
			}
		}
	} else {
		endpoint := s.target.Endpoint
		if endpoint[len(endpoint)-1:] == "/" {
			endpoint = endpoint[:len(endpoint)-1]
		}
		endpoint += path
		if query != "" {
			endpoint += "?" + query
		}
		var reader io.Reader
		if len(body) > 0 {
			reader = io.NopCloser(bytes.NewReader(body))
		}
		req, err := http.NewRequestWithContext(accessCtx, method, endpoint, reader)
		if err != nil {
			return 0, nil, ErrRuntimeTransport
		}
		req.GetBody = nil
		req.ContentLength = int64(len(body))
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, ErrRuntimeTransport
		}
		defer resp.Body.Close()
		response, err = io.ReadAll(io.LimitReader(resp.Body, activitytypes.RuntimeMaxBodyBytes+1))
		if err != nil {
			return 0, nil, ErrRuntimeTransport
		}
		status = resp.StatusCode
		contentType = resp.Header.Get("Content-Type")
	}
	if remenv.AgentAuthRejected(status) {
		return 0, nil, remenv.ErrAgentInvalidToken
	}
	media, _, mediaErr := mime.ParseMediaType(contentType)
	if mediaErr != nil || media != "application/json" {
		return 0, nil, ErrRuntimeTransport
	}
	if len(response) > activitytypes.RuntimeMaxBodyBytes {
		return 0, nil, ErrRuntimeTransport
	}
	return status, response, nil
}

func (s *RuntimeSender) Register(ctx context.Context, registration activitytypes.RuntimeRegistration) (activitytypes.RuntimeExecutorIdentity, error) {
	var result activitytypes.RuntimeExecutorIdentity
	err := s.metadata(ctx, false, "/api/environments/0/runtime-registration", registration, &result)
	if err == nil && (result.ManagerID != registration.ManagerID || result.RegistrationID != registration.RegistrationID || result.ExecutorGeneration == "") {
		err = ErrRuntimeTransport
	}
	return result, err
}
func (s *RuntimeSender) Resolve(ctx context.Context, request activitytypes.RuntimeTargetRequest) (activitytypes.RuntimeTargetMetadata, error) {
	var result activitytypes.RuntimeTargetMetadata
	// Earlier executors keep digest defaults and reject unknown metadata fields.
	if s.target.AgentContractVersion < 32 {
		request.Scheduled = false
	}
	if s.target.AgentContractVersion < runtimePreparationContract {
		request.PreparationKey = ""
	}
	if request.AcknowledgedUncertainty != "" && s.target.AgentContractVersion < activitytypes.RuntimePeerContractVersion {
		return result, remenv.ErrAgentUpdateRequired
	}
	if s.target.AgentContractVersion < runtimeConfirmationContract && runtimeDriftConfirmation(nil, request.Lifecycle) {
		return result, remenv.ErrAgentUpdateRequired
	}
	err := s.metadata(ctx, request.Lifecycle != nil, "/api/environments/0/runtime-target", request, &result)
	if err == nil && (result.Target.Kind != request.Target.Kind || !runtimeTargetValidInternal(result.Target) ||
		(result.Target.ID != request.Target.ID && (request.Target.Kind != "container" || runtimeFullContainerID(request.Target.ID) || !runtimeFullContainerID(result.Target.ID)))) {
		err = ErrRuntimeTransport
	}
	// The parent warning and echo come only from agents at contract 35; an echo
	// answers an acknowledgement and never arrives together with a warning.
	if err == nil && (result.Parent != nil || result.Unparented != nil) {
		if s.target.AgentContractVersion < imageDTO.RuntimeParentContractVersion || result.Target.Kind != "container" || result.Parent != nil && result.Unparented != nil {
			return activitytypes.RuntimeTargetMetadata{}, ErrRuntimeTransport
		}
		if u := result.Unparented; u != nil && (request.AcknowledgedUncertainty == "" || !imageDTO.ValidRuntimeParentEcho(u.Project, u.Reason)) {
			return activitytypes.RuntimeTargetMetadata{}, ErrRuntimeTransport
		}
		result.Parent = imageDTO.SafeRuntimeParentWarning("runtime.parent-unresolved", result.Parent)
	}
	if err == nil && result.PeerOverrides != nil {
		if request.AcknowledgedUncertainty == "" || imageDTO.SafeRuntimePeerOverrides(result.PeerOverrides) == nil {
			return activitytypes.RuntimeTargetMetadata{}, ErrRuntimeTransport
		}
		result.PeerOverrides = imageDTO.SafeRuntimePeerOverrides(result.PeerOverrides)
	}
	return result, err
}
func (s *RuntimeSender) metadata(ctx context.Context, lifecycle bool, path string, value, result any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return ErrRuntimeTransport
	}
	status, response, err := s.roundTrip(ctx, lifecycle, http.MethodPost, path, "", body)
	if err != nil {
		return err
	}
	if status != 200 {
		var problem imageDTO.OperationError
		if status >= 400 && status <= 599 && activitytypes.DecodeRuntimeJSON(response, &problem) == nil && !problem.Success {
			if imageDTO.ValidProblemCode(problem.Problem.Code) {
				refusal := imageDTO.Failure(problem.Problem.Code, status)
				refusal.Problem.Blocker = imageDTO.SafeRuntimeIdentityBlocker(problem.Problem.Code, problem.Problem.Blocker)
				if problem.Problem.Code == "update.image-binding-unsupported" {
					refusal.Problem.Binding = problem.Problem.Binding
				}
				refusal.Problem.Unreadable = imageDTO.SafeUnreadable(problem.Problem.Code, problem.Problem.Unreadable)
				if s.target.AgentContractVersion >= imageDTO.RuntimeParentContractVersion {
					refusal.Problem.EnvUnreadable = imageDTO.SafeRuntimeEnvUnreadable(problem.Problem.Code, problem.Problem.EnvUnreadable)
				}
				if s.target.AgentContractVersion < activitytypes.RuntimePeerContractVersion {
					refusal = runtimePeerLegacyProblem(refusal)
				}
				return refusal
			}
		}
		return ErrRuntimeTransport
	}
	if activitytypes.DecodeRuntimeJSON(response, result) != nil {
		return ErrRuntimeTransport
	}
	return nil
}

// SkipHealthWait decodes accepted and refused answers through the same bounded decoder.
func (s *RuntimeSender) SkipHealthWait(ctx context.Context, id activitytypes.RuntimeRunIdentity) (activitytypes.RuntimeHealthSkip, error) {
	refused := activitytypes.RuntimeHealthSkip{Result: "refused", Reason: "unsupported-agent"}
	if !activitytypes.RuntimeIdentityValid(id) {
		return refused, ErrRuntimeTransport
	}
	body, err := json.Marshal(activitytypes.RuntimeCancellation{Identity: id})
	if err != nil {
		return refused, ErrRuntimeTransport
	}
	status, response, err := s.roundTrip(ctx, false, http.MethodPost, "/api/environments/0/runtime-runs/"+url.PathEscape(id.RunID)+"/skip-health-wait", "", body)
	if errors.Is(err, remenv.ErrAgentUpdateRequired) {
		return refused, nil
	}
	if err != nil {
		return refused, err
	}
	var answer activitytypes.RuntimeHealthSkip
	if (status != 200 && status != 409) || activitytypes.DecodeRuntimeJSON(response, &answer) != nil || !answer.Valid() || (status == 200) != (answer.Result == "accepted") {
		return refused, ErrRuntimeTransport
	}
	return answer, nil
}
