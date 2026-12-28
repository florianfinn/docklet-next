// Source: getarcaneapp/arcane/backend/internal/auth/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed federated credentials; functional cut: removed OIDC and passkeys; M15 simple-user rights and identity contracts.

package auth

import (
	"context"
	"errors"
	"fmt"
	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Build one dummy credential on the first local sign-in, with the same hashing
// policy as real users; processes without local sign-in never pay for it.
var dummyLocalPasswordHash = sync.OnceValue(func() string {
	hash, err := user.NewUserService(nil, nil, nil).HashPassword("dummy-local-credential")
	if err != nil {
		panic(fmt.Errorf("initialize dummy local credential: %w", err))
	}
	return hash
})

// This seam counts comparisons in regression tests without timing assertions.
var validateLocalPassword = (*user.UserService).ValidatePassword

func (s *AuthService) AuthenticateLocalPrimary(ctx context.Context, username, password string) (*user.User, error) {
	localEnabled, err := s.IsLocalAuthEnabled(ctx)
	if err != nil {
		return nil, err
	}
	if !localEnabled {
		return nil, ErrLocalAuthDisabled
	}

	localUser, err := s.userService.GetUserByUsername(ctx, username)
	if err != nil && !errors.Is(err, common.ErrUserNotFound) {
		return nil, err
	}
	// An exact username wins, so another account cannot block it by using the same text as email.
	if localUser == nil && strings.Contains(username, "@") {
		localUser, err = s.userService.GetUserByEmail(ctx, username)
		if errors.Is(err, common.ErrAmbiguousUserEmail) {
			slog.WarnContext(ctx, "Rejecting email login: multiple accounts share this email", "email", username)
			localUser = nil
		} else if err != nil && !errors.Is(err, common.ErrUserNotFound) {
			return nil, err
		}
	}
	// Every refusal costs one password hash, so the answer time does not tell which accounts exist.
	if localUser == nil || localUser.DisabledAt != nil || localUser.PasswordHash == "" {
		_ = validateLocalPassword(s.userService, dummyLocalPasswordHash(), password)
		return nil, ErrInvalidCredentials
	}
	if validatePasswordErr := validateLocalPassword(s.userService, localUser.PasswordHash, password); validatePasswordErr != nil {
		return nil, ErrInvalidCredentials
	}

	signedInAt := time.Now()
	localUser.LastLogin = &signedInAt
	userID := localUser.ID
	s.runInBackground(ctx, "update_last_login", func(ctx context.Context) error {
		if recordErr := s.userService.RecordLogin(ctx, userID, signedInAt); recordErr != nil {
			return fmt.Errorf("failed to update user's last login time: %w", recordErr)
		}
		return nil
	})

	return localUser, nil
}

// CompleteLogin creates a session after local credentials are verified.
