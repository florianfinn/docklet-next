// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 preparation progress records, hub read route and agent progress read.

package activity

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/florianfinn/docklet-next/backend/internal/activity/preparation"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/userctx"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/florianfinn/docklet-next/types/base"
	updaterDTO "github.com/florianfinn/docklet-next/types/updater"
	"github.com/google/uuid"
)

// runtimePreparationContract is the first agent contract that accepts a
// preparation key and serves the progress read.
const runtimePreparationContract = 34

const runtimePreparationPath = "/api/environments/0/runtime-target/progress/"

// runtimePreparationKey accepts only the canonical lowercase UUID form.
func runtimePreparationKey(key string) bool {
	parsed, err := uuid.Parse(key)
	return err == nil && parsed.String() == key
}

// beginPreparationInternal registers the record of a fresh interactive stack
// update preflight. Remote records hold only the executor identity to read from.
func (h *RuntimeHTTPService) beginPreparationInternal(ctx context.Context, environmentID, key string, target RuntimeTarget, command RuntimeCommand) (context.Context, *preparation.Handle) {
	binding := preparation.Binding{Environment: environmentID, Project: target.ID, Actor: command.Actor.ID}
	var forward *preparation.Binding
	if environmentID != "0" {
		forward = &preparation.Binding{ManagerID: command.Store.ManagerID, RegistrationID: command.Store.RegistrationID, ExecutorGeneration: command.Store.ExecutorGeneration, Target: target.ID}
	}
	handle := h.service.preparations.Begin(ctx, key, binding, forward)
	if handle == nil {
		return ctx, nil
	}
	if forward != nil {
		return preparation.WithKey(ctx, key), handle
	}
	return preparation.WithReporter(ctx, handle), handle
}

// readPreparationInternal answers the hub progress read for the viewer who
// started the update, with the same grants the start required.
func (h *RuntimeHTTPService) readPreparationInternal(ctx context.Context, environmentID, projectID, key string) (updaterDTO.UpdatePreparation, error) {
	if h == nil || !h.ready.Load() {
		return preparation.Absent(), huma.Error503ServiceUnavailable("Runtime is not ready")
	}
	if h.ports.Agent {
		return preparation.Absent(), huma.Error409Conflict("Hub runtime admission required")
	}
	ps, _ := middleware.PermissionsFromContext(ctx)
	for _, right := range []string{runtimePermissionInternal(RuntimeUpdateProject), authz.PermActivitiesRead, authz.PermProjectsUpdate, authz.PermImagesPull, authz.PermImageUpdatesCheck} {
		if !ps.Allows(right, environmentID) {
			return preparation.Absent(), huma.Error403Forbidden("Stack update grants required")
		}
	}
	actor, ok := userctx.CurrentUserFromContext(ctx)
	if !ok || actor == nil {
		return preparation.Absent(), huma.Error403Forbidden("Authenticated actor required")
	}
	if !runtimePreparationKey(key) {
		return preparation.Absent(), huma.Error400BadRequest("Invalid preparation key")
	}
	result, forward := h.service.preparations.Get(key, preparation.Binding{Environment: environmentID, Project: projectID, Actor: actor.ID})
	if forward == nil {
		return result, nil
	}
	if h.ports.ReadPreparation == nil {
		return preparation.Absent(), nil
	}
	identity := activitytypes.RuntimeExecutorIdentity{ManagerID: forward.ManagerID, RegistrationID: forward.RegistrationID, ExecutorGeneration: forward.ExecutorGeneration}
	return h.ports.ReadPreparation(ctx, environmentID, identity, forward.Target, key)
}

// beginPreparationInternal registers the agent record of a hub-keyed preflight,
// bound to the registration and target this Resolve validated.
func (r *RuntimeReceiver) beginPreparationInternal(ctx context.Context, request activitytypes.RuntimeTargetRequest, target string) (context.Context, *preparation.Handle) {
	if request.PreparationKey == "" || request.Scheduled {
		return ctx, nil
	}
	binding := preparation.Binding{ManagerID: request.Registration.ManagerID, RegistrationID: request.Registration.RegistrationID, ExecutorGeneration: request.Registration.ExecutorGeneration, Target: target}
	handle := r.service.preparations.Begin(ctx, request.PreparationKey, binding, nil)
	if handle == nil {
		return ctx, nil
	}
	return preparation.WithReporter(ctx, handle), handle
}

// Preparation reads an agent record for the current registration only.
func (r *RuntimeReceiver) Preparation(key string, identity activitytypes.RuntimeExecutorIdentity, target string) updaterDTO.UpdatePreparation {
	r.binding.RLock()
	defer r.binding.RUnlock()
	if identity.ManagerID != r.store.ManagerID || identity.RegistrationID != r.store.RegistrationID || identity.ExecutorGeneration != r.store.ExecutorGeneration {
		return preparation.Absent()
	}
	result, _ := r.service.preparations.Get(key, preparation.Binding{ManagerID: identity.ManagerID, RegistrationID: identity.RegistrationID, ExecutorGeneration: identity.ExecutorGeneration, Target: target})
	return result
}

func runtimePreparationQuery(identity activitytypes.RuntimeExecutorIdentity, target string) string {
	return url.Values{"managerId": {identity.ManagerID}, "registrationId": {identity.RegistrationID}, "executorGeneration": {identity.ExecutorGeneration}, "targetId": {target}}.Encode()
}

func parseRuntimePreparationQuery(raw string) (activitytypes.RuntimeExecutorIdentity, string, bool) {
	if len(raw) > 2048 {
		return activitytypes.RuntimeExecutorIdentity{}, "", false
	}
	v, err := url.ParseQuery(raw)
	if err != nil || len(v) != 4 {
		return activitytypes.RuntimeExecutorIdentity{}, "", false
	}
	for _, key := range []string{"managerId", "registrationId", "executorGeneration", "targetId"} {
		if len(v[key]) != 1 || !runtimeTextInternal(v.Get(key), 256) {
			return activitytypes.RuntimeExecutorIdentity{}, "", false
		}
	}
	return activitytypes.RuntimeExecutorIdentity{ManagerID: v.Get("managerId"), RegistrationID: v.Get("registrationId"), ExecutorGeneration: v.Get("executorGeneration")}, v.Get("targetId"), true
}

// runtimePreparationHTTPInternal serves the agent progress read; credential and
// ingress checks already ran in runtimeReceiverHTTPInternal.
func runtimePreparationHTTPInternal(receiver *RuntimeReceiver, ctx huma.Context) {
	key := ctx.Param("key")
	body, readErr := io.ReadAll(io.LimitReader(ctx.BodyReader(), 1))
	identity, target, ok := parseRuntimePreparationQuery(ctx.URL().RawQuery)
	if readErr != nil || len(body) != 0 || !ok || !runtimePreparationKey(key) {
		runtimeHTTPErrorInternal(ctx, 400, "Invalid runtime request")
		return
	}
	ctx.SetHeader("Content-Type", "application/json")
	ctx.SetStatus(200)
	_ = json.MarshalWrite(ctx.BodyWriter(), receiver.Preparation(key, identity, target))
}

// Preparation reads an agent's progress record. Agents below contract 34 were
// never sent a key and answer the absent shape without a request.
func (s *RuntimeSender) Preparation(ctx context.Context, identity activitytypes.RuntimeExecutorIdentity, target, key string) (updaterDTO.UpdatePreparation, error) {
	if s == nil || s.target.AgentContractVersion < runtimePreparationContract {
		return preparation.Absent(), nil
	}
	if !runtimePreparationKey(key) {
		return preparation.Absent(), ErrRuntimeTransport
	}
	status, response, err := s.roundTrip(ctx, false, http.MethodGet, runtimePreparationPath+key, runtimePreparationQuery(identity, target), nil)
	if err != nil {
		return preparation.Absent(), err
	}
	var result updaterDTO.UpdatePreparation
	if status != 200 || activitytypes.DecodeRuntimeJSON(response, &result) != nil || !validRuntimePreparation(result) {
		return preparation.Absent(), ErrRuntimeTransport
	}
	return result, nil
}

// validRuntimePreparation bounds an agent answer before it reaches a browser.
func validRuntimePreparation(value updaterDTO.UpdatePreparation) bool {
	if value.Services == nil || len(value.Services) > updaterDTO.PreparationMaxServices || (!value.Available && len(value.Services) != 0) {
		return false
	}
	for _, row := range value.Services {
		if row.Name == "" || len(row.Name) > 128 || strings.TrimSpace(row.Name) != row.Name || !preparation.ValidState(row.State) {
			return false
		}
	}
	return true
}

type runtimePreparationInput struct {
	EnvironmentID string `path:"id"`
	ProjectID     string `path:"projectId"`
	Key           string `path:"key" doc:"Idempotency key of the pending update request"`
}

// registerPreparationRoute adds the hub progress read next to the update route.
func registerPreparationRoute(api huma.API, service *ActivityService) {
	middleware.RegisterWithPermission(api, huma.Operation{OperationID: "get-update-preparation", Method: http.MethodGet, Path: "/environments/{id}/updater/projects/{projectId}/update-preparation/{key}", Tags: []string{"Updater"},
		Summary: "Read the per-service check states of a pending stack update; unknown, expired and foreign keys read as not available"}, authz.PermProjectsDeploy,
		func(ctx context.Context, in *runtimePreparationInput) (*handlerutil.Out[updaterDTO.UpdatePreparation], error) {
			if service == nil || service.runtimeHTTP == nil {
				return nil, huma.Error503ServiceUnavailable("Runtime is not ready")
			}
			result, err := service.runtimeHTTP.readPreparationInternal(ctx, in.EnvironmentID, in.ProjectID, in.Key)
			if err != nil {
				var status huma.StatusError
				if errors.As(err, &status) {
					return nil, err
				}
				if access := handlerutil.AgentAccess(err); access != nil {
					return nil, access
				}
				if errors.Is(err, remenv.ErrAgentUpdateRequired) {
					return &handlerutil.Out[updaterDTO.UpdatePreparation]{Body: base.ApiResponse[updaterDTO.UpdatePreparation]{Success: true, Data: preparation.Absent()}}, nil
				}
				return nil, huma.Error503ServiceUnavailable("Preparation progress unavailable")
			}
			return &handlerutil.Out[updaterDTO.UpdatePreparation]{Body: base.ApiResponse[updaterDTO.UpdatePreparation]{Success: true, Data: result}}, nil
		})
}
