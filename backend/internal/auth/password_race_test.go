// Source: docklet-next/docs/design/identity.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proofs that a reset wins against every sign-in and write that started before it.

package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/florianfinn/docklet-next/backend/internal/session"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	authtypes "github.com/florianfinn/docklet-next/types/auth"
)

const (
	racePasswordBefore = "<Example-before-1!>"
	racePasswordReset  = "<Example-reset-2!>"
	racePasswordOther  = "<Example-other-3!>"
)

func raceFixture(t *testing.T) (*AuthService, *user.User) {
	t.Helper()
	svc, _, _ := modeTestFixture(t)
	svc.config.AuthMode = "local"
	hash, err := svc.userService.HashPassword(racePasswordBefore)
	require.NoError(t, err)
	account, err := svc.userService.CreateUser(t.Context(), &user.User{Username: "racer", PasswordHash: hash})
	require.NoError(t, err)
	return svc, account
}

func requireResetHolds(t *testing.T, svc *AuthService, id string) {
	t.Helper()
	stored, err := svc.userService.GetUserByID(t.Context(), id)
	require.NoError(t, err)
	require.NoError(t, svc.userService.ValidatePassword(stored.PasswordHash, racePasswordReset))
	require.True(t, stored.RequiresPasswordChange)
}

func TestSignInVerifiedBeforeAResetGetsNoSession(t *testing.T) {
	svc, account := raceFixture(t)
	verified, err := svc.AuthenticateLocalPrimary(t.Context(), "racer", racePasswordBefore)
	require.NoError(t, err)
	require.NoError(t, svc.userService.ResetInitialPassword(t.Context(), account.ID, racePasswordReset))
	_, err = svc.CompleteLogin(t.Context(), verified, authtypes.SessionMeta{}, session.UserSessionSourceLocal)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	requireResetHolds(t, svc, account.ID)
}

func TestSignInVerifiedBeforeADisableGetsNoSession(t *testing.T) {
	svc, account := raceFixture(t)
	verified, err := svc.AuthenticateLocalPrimary(t.Context(), "racer", racePasswordBefore)
	require.NoError(t, err)
	require.NoError(t, svc.userService.SetDisabled(t.Context(), account.ID, true))
	_, err = svc.CompleteLogin(t.Context(), verified, authtypes.SessionMeta{}, session.UserSessionSourceLocal)
	require.ErrorIs(t, err, ErrInvalidCredentials)
}

func TestStaleWritesKeepAReset(t *testing.T) {
	svc, account := raceFixture(t)
	stale, err := svc.userService.GetUserByID(t.Context(), account.ID)
	require.NoError(t, err)
	require.NoError(t, svc.userService.ResetInitialPassword(t.Context(), account.ID, racePasswordReset))

	require.NoError(t, svc.userService.RecordLogin(t.Context(), account.ID, time.Now()))
	stale.DisplayName = new("Changed")
	_, err = svc.userService.UpdateUser(t.Context(), stale, nil)
	require.NoError(t, err)
	_, err = svc.userService.ChangeVerifiedPassword(t.Context(), stale, racePasswordOther, "")
	require.ErrorIs(t, err, user.ErrPasswordReplaced)
	requireResetHolds(t, svc, account.ID)

	stored, err := svc.userService.GetUserByID(t.Context(), account.ID)
	require.NoError(t, err)
	require.Equal(t, "Changed", *stored.DisplayName)
	require.NotNil(t, stored.LastLogin, "an older profile write must not clear the sign-in time")
}

func TestUsernameWinsOverAnotherAccountsEmail(t *testing.T) {
	svc, account := raceFixture(t)
	hash, err := svc.userService.HashPassword(racePasswordOther)
	require.NoError(t, err)
	owner, err := svc.userService.CreateUser(t.Context(), &user.User{Username: "owner@example.com", PasswordHash: hash})
	require.NoError(t, err)

	account.Email = new("Owner@example.com")
	_, err = svc.userService.UpdateUser(t.Context(), account, nil)
	require.ErrorIs(t, err, user.ErrEmailTaken)
	// A duplicate from an older version neither blocks the owner nor its own later profile writes.
	require.NoError(t, svc.sessionService.Transaction(t.Context(), func(tx *gorm.DB) error {
		return tx.Model(&user.User{}).Where("id = ?", account.ID).Update("email", "owner@example.com").Error
	}))
	got, err := svc.AuthenticateLocalPrimary(t.Context(), "owner@example.com", racePasswordOther)
	require.NoError(t, err)
	require.Equal(t, owner.ID, got.ID)
	account.Email = new("owner@example.com")
	account.DisplayName = new("Still editable")
	_, err = svc.userService.UpdateUser(t.Context(), account, nil)
	require.NoError(t, err)
}

func TestEveryRefusedSignInRunsOneHash(t *testing.T) {
	svc, account := raceFixture(t)
	runs := 0
	previous := validateLocalPassword
	validateLocalPassword = func(s *user.UserService, hash, password string) error { runs++; return previous(s, hash, password) }
	t.Cleanup(func() { validateLocalPassword = previous })
	_, err := svc.userService.CreateUser(t.Context(), &user.User{Username: "proxy-only"})
	require.NoError(t, err)
	require.NoError(t, svc.userService.SetDisabled(t.Context(), account.ID, true))
	for _, name := range []string{"missing", "missing@example.com", "proxy-only", "racer"} {
		runs = 0
		_, err := svc.AuthenticateLocalPrimary(t.Context(), name, racePasswordBefore)
		require.ErrorIs(t, err, ErrInvalidCredentials, name)
		require.Equal(t, 1, runs, name)
	}
}

// The sign-in policy route sets a password only on the way into local sign-in.
func TestSignInChangeNeverReplacesAnActiveLocalPassword(t *testing.T) {
	svc, _, _ := modeTestFixture(t)
	svc.config.AuthMode = ""
	require.NoError(t, svc.InitializeSignIn(t.Context()))
	admin, err := svc.userService.GlobalAdministrator(t.Context())
	require.NoError(t, err)
	change := func(mode authtypes.SignInMode) error {
		_, err := svc.UpdateSignIn(t.Context(), httptest.NewRequest(http.MethodPut, "https://hub.example.com/", nil), admin.ID,
			authtypes.SignInUpdateRequest{SignInPolicyInput: authtypes.SignInPolicyInput{Mode: mode}, Password: new(racePasswordOther)}, authtypes.SessionMeta{})
		return err
	}
	require.NoError(t, svc.userService.ResetInitialPassword(t.Context(), admin.ID, racePasswordReset))
	var refused *PolicyError
	for _, mode := range []authtypes.SignInMode{authtypes.SignInModeLocal, authtypes.SignInModeNone} {
		require.ErrorAs(t, change(mode), &refused, mode)
		requireResetHolds(t, svc, admin.ID)
	}
	require.ErrorAs(t, passwordForModeChange(&Policy{Mode: authtypes.SignInModeLocal}), &refused)
	require.NoError(t, passwordForModeChange(&Policy{Mode: authtypes.SignInModeNone}))
}

// Local sign-in is activated and the account reset while an older change into local still hashes.
func TestSignInChangeRechecksTheModeBeforeItWrites(t *testing.T) {
	svc, _, _ := modeTestFixture(t)
	svc.config.AuthMode = ""
	require.NoError(t, svc.InitializeSignIn(t.Context()))
	admin, err := svc.userService.GlobalAdministrator(t.Context())
	require.NoError(t, err)
	local := svc.policy.Load()
	svc.policy.Store(&Policy{Mode: authtypes.SignInModeNone, Header: defaultProxyHeader})
	svc.policyMu.Lock() // Holds the older change before its write.
	done := make(chan error, 1)
	go func() {
		_, err := svc.UpdateSignIn(t.Context(), httptest.NewRequest(http.MethodPut, "https://hub.example.com/", nil), admin.ID,
			authtypes.SignInUpdateRequest{SignInPolicyInput: authtypes.SignInPolicyInput{Mode: authtypes.SignInModeLocal}, Password: new(racePasswordOther)}, authtypes.SessionMeta{})
		done <- err
	}()
	time.Sleep(500 * time.Millisecond)
	svc.policy.Store(local)
	require.NoError(t, svc.userService.ResetInitialPassword(t.Context(), admin.ID, racePasswordReset))
	svc.policyMu.Unlock()
	var refused *PolicyError
	require.ErrorAs(t, <-done, &refused)
	requireResetHolds(t, svc, admin.ID)
}

func TestSwitchingToNoneNeedsAnAcceptedHost(t *testing.T) {
	svc, _, _ := modeTestFixture(t)
	svc.config.AuthMode = ""
	require.NoError(t, svc.InitializeSignIn(t.Context()))
	admin, err := svc.userService.GlobalAdministrator(t.Context())
	require.NoError(t, err)
	change := func(host string) error {
		_, err := svc.UpdateSignIn(t.Context(), httptest.NewRequest(http.MethodPut, "https://"+host+"/", nil), admin.ID,
			authtypes.SignInUpdateRequest{SignInPolicyInput: authtypes.SignInPolicyInput{Mode: authtypes.SignInModeNone}}, authtypes.SessionMeta{})
		return err
	}
	require.ErrorIs(t, change("backend.example.net"), errNoneHost)
	require.Equal(t, authtypes.SignInModeLocal, svc.CurrentPolicy().Mode)
	require.NoError(t, change("hub.example.com"))
}

func TestPasswordRouteIsLimitedPerUser(t *testing.T) {
	svc, tokens, _ := modeTestFixture(t)
	router := setupTestRouter(svc, svc.userService, svc.settingsService)
	last := 0
	for range 6 {
		request := httptest.NewRequest(http.MethodPost, "https://hub.example.com/api/auth/password", strings.NewReader(fmt.Sprintf(`{"currentPassword":%q,"newPassword":%q}`, racePasswordReset, racePasswordOther)))
		request.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		request.Header.Set("Content-Type", "application/json")
		answer := httptest.NewRecorder()
		router.ServeHTTP(answer, request)
		last = answer.Code
	}
	require.Equal(t, http.StatusTooManyRequests, last)
}
