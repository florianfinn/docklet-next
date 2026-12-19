// Source: docklet-next/docs/design/runtime-control.md
// Revision: 230a4a3cb92c59cc15e1f6767abd18f017e05ca4b83835524aa8c20e50a89e46
// Retrieved: 2026-10-19
// License: Apache-2.0
// Deviations: Bounded remote runtime implementation with shared production route registration. M63 #871: agent preparation progress read.

package activity

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/florianfinn/docklet-next/backend/internal/auth"
	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	updaterDTO "github.com/florianfinn/docklet-next/types/updater"
)

// NewRuntimeReceiverHTTP builds a standalone agent-only Huma adapter. Production
// registration uses the same route, credential and ingress contracts.
func NewRuntimeReceiverHTTP(receiver *RuntimeReceiver, authentication *auth.AuthService, cfg *config.Config, budget time.Duration) (http.Handler, error) {
	if receiver == nil || authentication == nil || cfg == nil || !cfg.AgentMode || strings.TrimSpace(cfg.AgentToken) == "" {
		return nil, errRuntimeInvalidInternal
	}
	frozen := *cfg
	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("Runtime receiver", "0.0.0"))
	api.UseMiddleware(auth.NewHumaMiddleware(api, authentication, nil, nil, nil, &frozen))
	RegisterRuntimeReceiverRoutes(api, receiver, "/api")
	return RuntimeReceiverIngress(mux, budget), nil
}
func runtimeWriteAPIError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, common.NewAPIError(message, common.APIErrorCode(statusCodeInternal(status)), status))
}
func statusCodeInternal(status int) string {
	switch status {
	case 400, 413:
		return string(common.APIErrorCodeBadRequest)
	case 401:
		return string(common.APIErrorCodeUnauthorized)
	case 403:
		return string(common.APIErrorCodeForbidden)
	case 409:
		return string(common.APIErrorCodeConflict)
	case 408:
		return string(common.APIErrorCodeTimeout)
	default:
		return string(activitytypes.CodeRuntimeOutcomeUnknown)
	}
}
func runtimeHTTPErrorInternal(ctx huma.Context, status int, message string) {
	ctx.SetHeader("Content-Type", "application/json")
	ctx.SetStatus(status)
	_ = json.MarshalWrite(ctx.BodyWriter(), common.NewAPIError(message, common.APIErrorCode(statusCodeInternal(status)), status))
}
func runtimeReceiverHTTPInternal(receiver *RuntimeReceiver, ctx huma.Context) {
	if !middleware.HasAgentCredential(ctx.Context()) {
		runtimeHTTPErrorInternal(ctx, 403, "Agent credential required")
		return
	}
	if ok, _ := ctx.Context().Value(runtimeIngressKey{}).(bool); !ok {
		runtimeHTTPErrorInternal(ctx, 503, "Runtime ingress unavailable")
		return
	}
	if ctx.Context().Err() != nil {
		runtimeHTTPErrorInternal(ctx, 408, "Runtime admission interrupted")
		return
	}
	if receiver == nil {
		runtimeHTTPErrorInternal(ctx, 503, "Runtime receiver unavailable")
		return
	}
	if ctx.Operation().OperationID == "register-runtime-executor" || ctx.Operation().OperationID == "resolve-runtime-target" {
		runtimeMetadataHTTPInternal(receiver, ctx)
		return
	}
	if ctx.Operation().OperationID == "get-runtime-target-progress" {
		runtimePreparationHTTPInternal(receiver, ctx)
		return
	}
	var result RuntimeReceiverResult
	var err error
	execute := ctx.Operation().OperationID == "execute-runtime-run"
	if ctx.Method() == http.MethodGet {
		body, readErr := io.ReadAll(io.LimitReader(ctx.BodyReader(), 1))
		if readErr != nil || len(body) != 0 {
			runtimeHTTPErrorInternal(ctx, 400, "Invalid runtime request")
			return
		}
		id, parseErr := activitytypes.ParseRuntimeIdentityQuery(ctx.Param("runId"), ctx.URL().RawQuery)
		if parseErr != nil {
			runtimeHTTPErrorInternal(ctx, 400, "Invalid runtime request")
			return
		}
		result, err = receiver.Query(ctx.Context(), id)
	} else {
		body, readErr := io.ReadAll(io.LimitReader(ctx.BodyReader(), activitytypes.RuntimeMaxBodyBytes+1))
		var limit *http.MaxBytesError
		if len(body) > activitytypes.RuntimeMaxBodyBytes || errors.As(readErr, &limit) {
			runtimeHTTPErrorInternal(ctx, 413, "Runtime request too large")
			return
		}
		if readErr != nil {
			if ctx.Context().Err() != nil {
				runtimeHTTPErrorInternal(ctx, 408, "Runtime admission interrupted")
			} else {
				runtimeHTTPErrorInternal(ctx, 400, "Invalid runtime request")
			}
			return
		}
		if execute {
			var envelope activitytypes.RuntimeExecutionEnvelope
			if ctx.URL().RawQuery != "" || activitytypes.DecodeRuntimeJSON(body, &envelope) != nil {
				runtimeHTTPErrorInternal(ctx, 400, "Invalid runtime request")
				return
			}
			if runtimeRecreateOperation(envelope.Operation) && !runtimeRecreateWireBound(body) {
				runtimeHTTPErrorInternal(ctx, 400, "Recreate edit too large")
				return
			}
			if envelope.Options.AcknowledgedUncertainty != "" && !runtimePeerHubCapable(ctx) {
				runtimeHTTPErrorInternal(ctx, 409, "Hub update required")
				return
			}
			result, err = receiver.Execute(ctx.Context(), envelope)
		} else {
			var request activitytypes.RuntimeCancellation
			if ctx.URL().RawQuery != "" || activitytypes.DecodeRuntimeJSON(body, &request) != nil || request.Identity.RunID != ctx.Param("runId") {
				runtimeHTTPErrorInternal(ctx, 400, "Invalid runtime request")
				return
			}
			if ctx.Operation().OperationID == "skip-runtime-health-wait" {
				answer, skipErr := receiver.SkipHealthWait(ctx.Context(), request.Identity)
				if skipErr != nil {
					runtimeHTTPErrorInternal(ctx, 409, "Runtime identity conflict")
					return
				}
				ctx.SetHeader("Content-Type", "application/json")
				if answer.Result == "accepted" {
					ctx.SetStatus(200)
				} else {
					ctx.SetStatus(409)
				}
				_ = json.MarshalWrite(ctx.BodyWriter(), answer)
				return
			}
			result, err = receiver.Cancel(ctx.Context(), request.Identity, request.Attribution)
		}
	}
	if err != nil {
		var gate *GateConflict
		var conflict *runtimeConflictInternal
		var store *RuntimeStoreError
		switch {
		case execute && errors.As(err, &gate):
			refusal := activitytypes.RuntimeExecutionRefusal{Code: activitytypes.Code(gate.Code)}
			if refusal.Safe() {
				ctx.SetHeader("Content-Type", "application/json")
				ctx.SetStatus(409)
				_ = json.MarshalWrite(ctx.BodyWriter(), refusal)
				return
			}
		case errors.As(err, &conflict):
			runtimeHTTPErrorInternal(ctx, 409, "Runtime identity conflict")
			return
		case errors.Is(err, errRuntimeInvalidInternal):
			runtimeHTTPErrorInternal(ctx, 400, "Invalid runtime request")
			return
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			runtimeHTTPErrorInternal(ctx, 408, "Runtime admission interrupted")
			return
		case errors.As(err, &store):
			runtimeHTTPErrorInternal(ctx, 503, "Runtime outcome unavailable")
			return
		}
		runtimeHTTPErrorInternal(ctx, 503, "Runtime outcome unavailable")
		return
	}
	outcome := activitytypes.RuntimeExecutionOutcome{Identity: result.Identity, State: result.State, Detail: result.Detail}
	if activitytypes.ValidateRuntimeOutcome(outcome, result.Identity) != nil {
		runtimeHTTPErrorInternal(ctx, 503, "Runtime detail unavailable")
		return
	}
	ctx.SetHeader("Content-Type", "application/json")
	ctx.SetStatus(200)
	_ = json.MarshalWrite(ctx.BodyWriter(), outcome)
}

// RegisterRuntimeReceiverRoutes is the actual agent module registration source.
// Direct and Edge ingress must wrap the router before auth/body assembly.
func RegisterRuntimeReceiverRoutes(api huma.API, receiver *RuntimeReceiver, prefix string) {
	if api.OpenAPI().Components.SecuritySchemes == nil {
		api.OpenAPI().Components.SecuritySchemes = map[string]*huma.SecurityScheme{}
	}
	api.OpenAPI().Components.SecuritySchemes["AgentCredential"] = &huma.SecurityScheme{Type: "apiKey", In: "header", Name: remenv.HeaderAgentToken, Description: "Trusted manager-to-agent credential; ordinary bearer, administrator and bootstrap credentials are refused"}
	for _, route := range []struct {
		method, path, operation string
		input, output           reflect.Type
	}{
		{http.MethodPost, "/environments/0/runtime-runs", "execute-runtime-run", reflect.TypeFor[activitytypes.RuntimeExecutionEnvelope](), reflect.TypeFor[activitytypes.RuntimeExecutionOutcome]()},
		{http.MethodGet, "/environments/0/runtime-runs/{runId}", "get-runtime-run-outcome", nil, reflect.TypeFor[activitytypes.RuntimeExecutionOutcome]()},
		{http.MethodPost, "/environments/0/runtime-runs/{runId}/cancel", "cancel-runtime-run", reflect.TypeFor[activitytypes.RuntimeCancellation](), reflect.TypeFor[activitytypes.RuntimeExecutionOutcome]()},
		{http.MethodPost, "/environments/0/runtime-runs/{runId}/skip-health-wait", "skip-runtime-health-wait", reflect.TypeFor[activitytypes.RuntimeCancellation](), reflect.TypeFor[activitytypes.RuntimeHealthSkip]()},
		{http.MethodPost, "/environments/0/runtime-registration", "register-runtime-executor", reflect.TypeFor[activitytypes.RuntimeRegistration](), reflect.TypeFor[activitytypes.RuntimeExecutorIdentity]()},
		{http.MethodPost, "/environments/0/runtime-target", "resolve-runtime-target", reflect.TypeFor[activitytypes.RuntimeTargetRequest](), reflect.TypeFor[activitytypes.RuntimeTargetMetadata]()},
		{http.MethodGet, "/environments/0/runtime-target/progress/{key}", "get-runtime-target-progress", nil, reflect.TypeFor[updaterDTO.UpdatePreparation]()},
	} {
		op := &huma.Operation{OperationID: route.operation, Method: route.method, Path: prefix + route.path, Tags: []string{"Runtime"}, Security: []map[string][]string{{"AgentCredential": {}}}, MaxBodyBytes: activitytypes.RuntimeMaxBodyBytes}
		if route.input != nil {
			op.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: api.OpenAPI().Components.Schemas.Schema(route.input, true, "")}}}
		}
		op.Responses = map[string]*huma.Response{"200": {Description: "Authenticated runtime evidence", Content: map[string]*huma.MediaType{"application/json": {Schema: api.OpenAPI().Components.Schemas.Schema(route.output, true, "")}}}, "409": {Description: "Identity conflict; only a minimal Execute busy/cancelling refusal is negative authority"}, "503": {Description: "Runtime evidence unavailable"}}
		errorSchema := &huma.Schema{OneOf: []*huma.Schema{api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[common.APIError](), true, ""), api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")}}
		for _, status := range []int{400, 401, 403, 408, 413, 503} {
			op.Responses[strconv.Itoa(status)] = &huma.Response{Description: "Bounded authenticated runtime request refused; no execution authority", Content: map[string]*huma.MediaType{"application/json": {Schema: errorSchema}}}
		}
		op.Responses["409"].Content = map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{OneOf: []*huma.Schema{api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[activitytypes.RuntimeExecutionRefusal](), true, ""), errorSchema}}}}

		if route.operation == "skip-runtime-health-wait" {
			op.Responses["409"].Content = map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{OneOf: []*huma.Schema{api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[activitytypes.RuntimeHealthSkip](), true, ""), errorSchema}}}}
		}
		if route.operation == "resolve-runtime-target" {
			for _, status := range []string{"400", "404", "409", "500", "502", "503"} {
				op.Responses[status] = &huma.Response{Description: "Neutral frozen image preflight refusal or runtime metadata failure", Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{OneOf: []*huma.Schema{errorSchema, api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[imageDTO.OperationError](), true, "")}}}}}
			}
		}
		if strings.Contains(route.path, "{runId}") {
			op.Parameters = append(op.Parameters, &huma.Param{Name: "runId", In: "path", Required: true, Schema: &huma.Schema{Type: "string", Format: "uuid"}})
		}
		if route.operation == "get-runtime-target-progress" {
			op.Parameters = append(op.Parameters, &huma.Param{Name: "key", In: "path", Required: true, Schema: &huma.Schema{Type: "string", Format: "uuid"}})
			for _, name := range []string{"managerId", "registrationId", "executorGeneration", "targetId"} {
				op.Parameters = append(op.Parameters, &huma.Param{Name: name, In: "query", Required: true, Schema: &huma.Schema{Type: "string"}})
			}
		} else if route.method == http.MethodGet {
			for _, name := range []string{"managerId", "registrationId", "executorGeneration", "requestDigest"} {
				op.Parameters = append(op.Parameters, &huma.Param{Name: name, In: "query", Required: true, Schema: &huma.Schema{Type: "string"}})
			}
		}
		api.OpenAPI().AddOperation(op)
		api.Adapter().Handle(op, api.Middlewares().Handler(func(ctx huma.Context) { runtimeReceiverHTTPInternal(receiver, ctx) }))
	}
}
