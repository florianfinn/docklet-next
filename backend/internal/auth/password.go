// Source: getarcaneapp/arcane/backend/internal/auth/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Split from service.go; replaces only the verified password.

package auth

import (
	"context"
	"errors"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/validation"
)

func (s *AuthService) ChangePassword(ctx context.Context, userID, currentPassword, newPassword, currentSessionID string) error {
	if s.sessionService == nil {
		return common.Classify(common.ErrUnavailable, errors.New("Session service is not configured")) //nolint:staticcheck // Preserve the existing error message.
	}

	localUser, err := s.userService.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}

	if localUser.PasswordHash != "" {
		if validatePasswordErr := s.userService.ValidatePassword(localUser.PasswordHash, currentPassword); validatePasswordErr != nil {
			return ErrInvalidCredentials
		}
	}

	policy := s.passwordPolicyInternal(ctx)
	if validatePasswordPolicyErr := validation.ValidatePasswordPolicy(newPassword, policy); validatePasswordPolicyErr != nil {
		return common.Classify(common.ErrValidation, validatePasswordPolicyErr)
	}

	if _, err = s.userService.ChangeVerifiedPassword(ctx, localUser, newPassword, currentSessionID); err != nil {
		if errors.Is(err, user.ErrPasswordReplaced) {
			return ErrInvalidCredentials
		}
		return err
	}
	// The current session's cached user still carries the old password flags.
	s.InvalidateUserTokenCache(userID)
	return nil
}
