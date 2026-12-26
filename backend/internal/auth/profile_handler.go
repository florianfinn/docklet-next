// Source: getarcaneapp/arcane/backend/internal/auth/handler.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Split from handler.go; refuses an email that another account uses.

package auth

import (
	"context"
	"errors"

	"github.com/danielgtaylor/huma/v2"
	"github.com/florianfinn/docklet-next/types/base"
	"github.com/florianfinn/docklet-next/types/user"

	userdomain "github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
)

// UpdateMyProfile lets the current user update their own display name and email.
func (h *AuthHandler) UpdateMyProfile(ctx context.Context, input *UpdateMyProfileInput) (*handlerutil.Out[user.User], error) {
	currentUser, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}

	userModel, err := h.userService.GetUser(ctx, currentUser.ID)
	if err != nil {
		return nil, huma.Error500InternalServerError("Failed to get user information")
	}

	if input.Body.DisplayName != nil {
		userModel.DisplayName = input.Body.DisplayName
	}
	if input.Body.Email != nil {
		normalized, normalizeOptionalEmailErr := userdomain.NormalizeOptionalEmail(input.Body.Email)
		if normalizeOptionalEmailErr != nil {
			return nil, huma.Error400BadRequest(normalizeOptionalEmailErr.Error())
		}
		userModel.Email = normalized
	}
	if input.Body.Locale != nil {
		userModel.Locale = input.Body.Locale
	}
	if input.Body.TimeFormat != nil {
		userModel.TimeFormat = *input.Body.TimeFormat
	}
	if input.Body.FontSize != nil {
		userModel.FontSize = input.Body.FontSize
	}
	if p := input.Body.Preferences; p != nil {
		if validatePreferencesErr := validatePreferencesInternal(p); validatePreferencesErr != nil {
			return nil, validatePreferencesErr
		}
		mergePreferencesInternal(&userModel.Preferences, p)
	}

	updated, err := h.userService.UpdateUser(ctx, userModel, nil)
	if errors.Is(err, userdomain.ErrEmailTaken) {
		return nil, huma.Error409Conflict(userdomain.ErrEmailTaken.Error())
	}
	if err != nil {
		return nil, huma.Error500InternalServerError("Failed to update user")
	}
	h.authService.InvalidateUserTokenCache(updated.ID)

	out, err := h.userService.ToUserResponseDto(ctx, *updated)
	if err != nil {
		return nil, huma.Error500InternalServerError("Failed to map user")
	}

	return &handlerutil.Out[user.User]{
		Body: base.ApiResponse[user.User]{
			Success: true,
			Data:    out,
		},
	}, nil
}
