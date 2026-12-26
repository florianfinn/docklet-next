// Source: getarcaneapp/arcane/backend/internal/volume/children/workspace/module.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; Helper incompatibility and path policy refusal response schemas.

package workspace

import (
	"context"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
	"github.com/florianfinn/docklet-next/types/volume"
)

// RegisterRoutes registers the volume workspace endpoints.
func RegisterRoutes(api huma.API, h *Handler) {
	basePath := "/environments/{id}/volumes/{volumeName}/workspace"
	tag := "Volume Workspace"
	handlerutil.RegisterSecured(api, handlerutil.Operation("get-volume-workspace", http.MethodGet, basePath, "Get volume workspace", "", tag), authz.PermVolumesRead, h.GetVolumeWorkspace)
	handlerutil.RegisterSecured(
		api,
		handlerutil.Operation(
			"get-volume-workspace-file",
			http.MethodGet,
			basePath+"/file",
			"Get volume workspace file",
			"",
			tag,
		),
		authz.PermVolumesRead,
		h.GetVolumeWorkspaceFile,
	)
	handlerutil.RegisterSecured(
		api,
		handlerutil.Operation(
			"download-volume-workspace-file",
			http.MethodGet,
			basePath+"/file/download",
			"Download volume workspace file",
			"",
			tag,
		),
		authz.PermVolumesRead,
		h.DownloadVolumeWorkspaceFile,
	)
	updateOperation := handlerutil.Operation("update-volume-workspace", http.MethodPut, basePath, "Update volume workspace", "", tag)
	updateOperation.RequestBody = handlerutil.WorkspaceMultipartRequestBody("JSON encoded volume workspace manifest")
	updateOperation = handlerutil.BoundMultipart(api, updateOperation, func(context.Context) int64 {
		return handlerutil.WorkspaceUploadLimit(h.maxFileSizeBytes())
	})
	handlerutil.RegisterSecured(api, updateOperation, authz.PermVolumesRead, h.UpdateVolumeWorkspace)
	for _, route := range []struct{ path, method string }{{basePath, "GET"}, {basePath, "PUT"}, {basePath + "/file", "GET"}, {basePath + "/file/download", "GET"}} {
		item := api.OpenAPI().Paths[route.path]
		operation := item.Get
		if route.method == "PUT" {
			operation = item.Put
		}
		operation.Responses["503"] = &huma.Response{Description: "Helper incompatible or temporarily unavailable; no file access occurred", Content: map[string]*huma.MediaType{"application/problem+json": {Schema: &huma.Schema{OneOf: []*huma.Schema{
			api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[volume.HelperIncompatibleError](), true, ""),
			api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[volume.HelperUnavailableError](), true, ""),
		}}}}}
		operation.Responses["422"] = &huma.Response{Description: "Workspace path policy refusal or validation failure", Content: map[string]*huma.MediaType{"application/problem+json": {Schema: &huma.Schema{OneOf: []*huma.Schema{
			api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[volume.WorkspaceProblem](), true, ""),
			api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[huma.ErrorModel](), true, ""),
		}}}}}
	}

}
