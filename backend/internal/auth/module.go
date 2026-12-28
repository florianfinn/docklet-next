// Source: getarcaneapp/arcane/backend/internal/auth/module.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed OIDC and passkeys; M17 runtime history and personal preferences; M29 first-run claim and sign-in policy routes.

// Package auth owns authentication, token issuance and verification, login
// session policy, and the authentication HTTP surface.
package auth

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
)

type Module struct {
	service  *AuthService
	user     *user.UserService
	settings *settings.SettingsService
}

func New(
	service *AuthService,
	userService *user.UserService,
	settingsService *settings.SettingsService,
) *Module {
	return &Module{service: service, user: userService, settings: settingsService}
}

func (m *Module) Service() *AuthService {
	if m == nil {
		return nil
	}
	return m.service
}

func (m *Module) RegisterRoutes(api huma.API) {
	if m == nil {
		RegisterAuth(api, nil, nil, nil)
		return
	}
	RegisterAuth(api, m.user, m.service, m.settings)
}

// RegisterAuth registers authentication routes using Huma.
func RegisterAuth(
	api huma.API,
	userService *user.UserService,
	authService *AuthService,
	settingsService *settings.SettingsService,
) {
	h := &AuthHandler{
		userService:     userService,
		authService:     authService,
		settingsService: settingsService,
	}
	h.registerUIPreferences(api)
	registerSetupRoutesInternal(api, h)
	huma.Register(api, huma.Operation{
		OperationID: "get-sign-in-mode",
		Method:      http.MethodGet,
		Path:        "/auth/mode",
		Summary:     "Get active sign-in mode",
		Description: "Read the active sign-in mode and whether first-run setup is pending. Requests with cookies in every mode require the X-CSRF-Token response header and hub Origin for writes. In local mode cookie-less validated Bearer/API-key requests use explicit credentials instead. Proxy mode requires the configured identity header from a trusted direct peer.",
		Tags:        []string{"Auth"},
		Security:    []map[string][]string{},
	}, h.GetSignInMode)

	huma.Register(api, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/auth/login",
		Summary:     "Login",
		Description: "Authenticate a user with username and password",
		Tags:        []string{"Auth"},
		Security:    []map[string][]string{},
	}, h.Login)

	huma.Register(api, huma.Operation{
		OperationID: "logout",
		Method:      http.MethodPost,
		Path:        "/auth/logout",
		Summary:     "Logout",
		Description: "Clear authentication session",
		Tags:        []string{"Auth"},
		Security:    []map[string][]string{},
	}, h.Logout)

	huma.Register(api, huma.Operation{
		OperationID: "get-current-user",
		Method:      http.MethodGet,
		Path:        "/auth/me",
		Summary:     "Get current user",
		Description: "Get the currently authenticated user's information",
		Tags:        []string{"Auth"},
		Security:    handlerutil.DefaultOperationSecurity(),
	}, h.GetCurrentUser)

	huma.Register(api, huma.Operation{
		OperationID: "refresh-token",
		Method:      http.MethodPost,
		Path:        "/auth/refresh",
		Summary:     "Refresh token",
		Description: "Obtain a new access token using a refresh token",
		Tags:        []string{"Auth"},
		Security:    []map[string][]string{},
	}, h.RefreshToken)

	huma.Register(api, huma.Operation{
		OperationID: "change-password",
		Method:      http.MethodPost,
		Path:        "/auth/password",
		Summary:     "Change password",
		Description: "Change the current user's password",
		Tags:        []string{"Auth"},
		Security:    handlerutil.DefaultOperationSecurity(),
		Middlewares: middleware.PerUserRateLimit(api, 5, 5),
	}, h.ChangePassword)

	huma.Register(api, huma.Operation{
		OperationID: "logout-all-other-sessions",
		Method:      http.MethodPost,
		Path:        "/auth/sessions/logout-all",
		Summary:     "Logout all other sessions",
		Description: "Revoke every session for the current user except the one making this request",
		Tags:        []string{"Auth"},
		Security:    handlerutil.DefaultOperationSecurity(),
	}, h.LogoutAllOtherSessions)

	huma.Register(api, huma.Operation{
		OperationID: "update-my-profile",
		Method:      http.MethodPut,
		Path:        "/auth/me/profile",
		Summary:     "Update own profile",
		Description: "Update the current user's display name and email.",
		Tags:        []string{"Auth"},
		Security:    handlerutil.DefaultOperationSecurity(),
	}, h.UpdateMyProfile)

	huma.Register(api, handlerutil.BoundMultipart(api, huma.Operation{
		OperationID: "upload-my-avatar",
		Method:      http.MethodPost,
		Path:        "/auth/me/avatar",
		Summary:     "Upload own avatar",
		Description: "Upload a custom profile picture (PNG, JPEG or WebP). Replaces any existing avatar.",
		Tags:        []string{"Auth"},
		Security:    handlerutil.DefaultOperationSecurity(),
		RequestBody: &huma.RequestBody{
			Required: true,
			Content: map[string]*huma.MediaType{
				"multipart/form-data": {
					Schema: &huma.Schema{
						Type: "object",
						Properties: map[string]*huma.Schema{
							"file": {Type: "string", Format: "binary"},
						},
					},
				},
			},
		},
	}, func(ctx context.Context) int64 {
		return handlerutil.SingleUploadLimit(int64(h.avatarMaxUploadSizeMbInternal(ctx)) << 20)
	}), h.UploadMyAvatar)

	huma.Register(api, huma.Operation{
		OperationID: "delete-my-avatar",
		Method:      http.MethodDelete,
		Path:        "/auth/me/avatar",
		Summary:     "Delete own avatar",
		Description: "Remove the current user's custom profile picture, reverting to the default avatar.",
		Tags:        []string{"Auth"},
		Security:    handlerutil.DefaultOperationSecurity(),
	}, h.DeleteMyAvatar)
}
