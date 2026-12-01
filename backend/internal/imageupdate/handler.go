// Source: getarcaneapp/arcane/backend/internal/imageupdate/handler.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; M18 live scheduling, policy and contract foundation.

package imageupdate

import (
	"context"
	"go.getarcane.app/kit/pkg"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/florianfinn/docklet-next/types/base"
	"github.com/florianfinn/docklet-next/types/image"
	"github.com/florianfinn/docklet-next/types/imageupdate"

	"github.com/florianfinn/docklet-next/backend/pkg/utils"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
)

type ImageUpdateHandler struct {
	imageUpdateService       *ImageUpdateService
	getUpdateInfoByImageRefs func(context.Context, []string) (map[string]*image.UpdateInfo, error)
	appCtx                   context.Context
}

type CheckImageUpdateInput struct {
	EnvironmentID string `path:"id" doc:"Environment ID"`
	ImageRef      string `query:"imageRef" doc:"Image reference"`
}

type CheckImageUpdateByIDInput struct {
	EnvironmentID string `path:"id" doc:"Environment ID"`
	ImageID       string `path:"imageId" doc:"Image ID"`
}

type CheckMultipleImagesInput struct {
	EnvironmentID string `path:"id" doc:"Environment ID"`
	Body          imageupdate.BatchImageUpdateRequest
}

type CheckAllImagesInput struct {
	EnvironmentID string `path:"id" doc:"Environment ID"`
	Body          imageupdate.CheckAllImagesRequest
}

type GetUpdateInfoByRefsInput struct {
	EnvironmentID string `path:"id" doc:"Environment ID"`
	ImageRefs     string `query:"imageRefs" doc:"Comma-separated image references"`
}

type GetUpdateSummaryInput struct {
	EnvironmentID string `path:"id" doc:"Environment ID"`
}

func (h *ImageUpdateHandler) CheckImageUpdate(ctx context.Context, input *CheckImageUpdateInput) (*handlerutil.Out[imageupdate.Response], error) {
	if input.ImageRef == "" {
		return nil, huma.Error400BadRequest("imageRef query parameter is required")
	}

	runtimeCtx := utils.ActivityRuntimeContext(ctx, h.appCtx)
	result, err := readHost(runtimeCtx, h.imageUpdateService, input.EnvironmentID, "GET", "/api/environments/0/image-updates/check?imageRef="+url.QueryEscape(input.ImageRef), nil, func() (*imageupdate.Response, error) {
		return h.imageUpdateService.ReadUpdateInfo(runtimeCtx, input.ImageRef)
	})
	if err != nil {
		return nil, image.Neutral(err, "update.check-unavailable", 503)
	}

	return &handlerutil.Out[imageupdate.Response]{
		Body: base.ApiResponse[imageupdate.Response]{
			Success: true,
			Data:    *result,
		},
	}, nil
}

func (h *ImageUpdateHandler) CheckLocalImageUpdate(ctx context.Context, input *CheckImageUpdateInput) (*handlerutil.Out[imageupdate.Response], error) {
	result, err := h.imageUpdateService.ReadHostLocalUpdateInfo(utils.ActivityRuntimeContext(ctx, h.appCtx), input.EnvironmentID, input.ImageRef)
	if err != nil {
		return nil, image.Neutral(err, "update.check-unavailable", 503)
	}
	return &handlerutil.Out[imageupdate.Response]{
		Body: base.ApiResponse[imageupdate.Response]{Success: true, Data: *result},
	}, nil
}

func (h *ImageUpdateHandler) CheckImageUpdateByID(ctx context.Context, input *CheckImageUpdateByIDInput) (*handlerutil.Out[imageupdate.Response], error) {
	if input.ImageID == "" {
		return nil, huma.Error400BadRequest("imageId parameter is required")
	}

	runtimeCtx := utils.ActivityRuntimeContext(ctx, h.appCtx)
	result, err := readHost(runtimeCtx, h.imageUpdateService, input.EnvironmentID, "GET", "/api/environments/0/image-updates/check/"+url.PathEscape(input.ImageID), nil, func() (*imageupdate.Response, error) {
		return h.imageUpdateService.ReadUpdateByID(runtimeCtx, input.ImageID)
	})
	if err != nil {
		return nil, image.Neutral(err, "update.check-unavailable", 503)
	}

	return &handlerutil.Out[imageupdate.Response]{
		Body: base.ApiResponse[imageupdate.Response]{
			Success: true,
			Data:    *result,
		},
	}, nil
}

func (h *ImageUpdateHandler) CheckMultipleImages(ctx context.Context, input *CheckMultipleImagesInput) (*handlerutil.Out[imageupdate.BatchResponse], error) {
	if input.Body.Credentials != nil || input.Body.InlineCredentialsProvided {
		return nil, image.Failure("registry.inline-credentials-not-allowed", 400)
	}
	// Empty batch is valid - return empty results
	if len(input.Body.ImageRefs) == 0 {
		return &handlerutil.Out[imageupdate.BatchResponse]{
			Body: base.ApiResponse[imageupdate.BatchResponse]{
				Success: true,
				Data:    imageupdate.BatchResponse{},
			},
		}, nil
	}

	runtimeCtx := utils.ActivityRuntimeContext(ctx, h.appCtx)
	results, err := readHost(runtimeCtx, h.imageUpdateService, input.EnvironmentID, "POST", "/api/environments/0/image-updates/check-batch", input.Body, func() (imageupdate.BatchResponse, error) {
		return h.imageUpdateService.ReadMultiple(runtimeCtx, input.Body.ImageRefs)
	})
	if err != nil {
		return nil, image.Neutral(err, "update.check-unavailable", 503)
	}

	return &handlerutil.Out[imageupdate.BatchResponse]{
		Body: base.ApiResponse[imageupdate.BatchResponse]{
			Success: true,
			Data:    results,
		},
	}, nil
}

func (h *ImageUpdateHandler) CheckAllImages(ctx context.Context, input *CheckAllImagesInput) (*handlerutil.Out[imageupdate.BatchResponse], error) {
	if input.Body.Credentials != nil || input.Body.InlineCredentialsProvided {
		return nil, image.Failure("registry.inline-credentials-not-allowed", 400)
	}
	runtimeCtx := utils.ActivityRuntimeContext(ctx, h.appCtx)
	results, err := readHost(runtimeCtx, h.imageUpdateService, input.EnvironmentID, "POST", "/api/environments/0/image-updates/check-all", input.Body, func() (imageupdate.BatchResponse, error) { return h.imageUpdateService.ReadAll(runtimeCtx) })
	if err != nil {
		return nil, image.Neutral(err, "update.check-unavailable", 503)
	}

	return &handlerutil.Out[imageupdate.BatchResponse]{
		Body: base.ApiResponse[imageupdate.BatchResponse]{
			Success: true,
			Data:    results,
		},
	}, nil
}

func (h *ImageUpdateHandler) GetUpdateInfoByRefs(ctx context.Context, input *GetUpdateInfoByRefsInput) (*handlerutil.Out[map[string]*image.UpdateInfo], error) {
	imageRefs := kit.Unique(kit.TrimNonEmpty(strings.Split(input.ImageRefs, ",")))
	if len(imageRefs) == 0 {
		return &handlerutil.Out[map[string]*image.UpdateInfo]{
			Body: base.ApiResponse[map[string]*image.UpdateInfo]{
				Success: true,
				Data:    map[string]*image.UpdateInfo{},
			},
		}, nil
	}

	result, err := h.getUpdateInfoByImageRefs(ctx, imageRefs)
	if err != nil {
		return nil, image.Neutral(err, "update.check-unavailable", 503)
	}

	return &handlerutil.Out[map[string]*image.UpdateInfo]{
		Body: base.ApiResponse[map[string]*image.UpdateInfo]{
			Success: true,
			Data:    result,
		},
	}, nil
}

func (h *ImageUpdateHandler) GetUpdateSummary(ctx context.Context, input *GetUpdateSummaryInput) (*handlerutil.Out[imageupdate.Summary], error) {
	summary, err := h.imageUpdateService.GetUpdateSummary(ctx)
	if err != nil {
		return nil, image.Neutral(err, "update.check-unavailable", 503)
	}

	return &handlerutil.Out[imageupdate.Summary]{
		Body: base.ApiResponse[imageupdate.Summary]{
			Success: true,
			Data:    *summary,
		},
	}, nil
}
