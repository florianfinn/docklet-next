// Source: docklet-next/docs/design/identity.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proofs for the host check in none mode.

package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/types/user"
)

func TestBrowserHostAllowed(t *testing.T) {
	const appURL = "https://Hub.example.com:8443"
	for host, want := range map[string]bool{
		"hub.example.com": true, "HUB.example.com:3552": true, "hub.example.com.": true,
		"localhost:3552": true, "127.0.0.1:3552": true, "192.0.2.10": true, "[2001:db8::1]:3552": true, "[2001:db8::1]": true,
		"docklet": true, "hub:3552": true,
		"attacker.example.org": false, "hub.example.com.attacker.example.org": false, "local.example.org": false,
		"192.0.2.10.example.org": false, "": false,
	} {
		require.Equal(t, want, browserHostAllowedInternal(host, appURL), host)
	}
	for _, suffix := range localNameSuffixes {
		require.True(t, browserHostAllowedInternal("example"+suffix+":3552", appURL), suffix)
		require.False(t, browserHostAllowedInternal("example"+suffix+".example.org", appURL), suffix)
	}
}

func TestNoneModeRefusesAForeignHost(t *testing.T) {
	svc, _, _ := modeTestFixture(t)
	for _, surface := range []string{"huma", "echo"} {
		svc.config.AuthMode = "none"
		router := modeTestRouter(t, svc, surface, false)
		get := func(host string) *httptest.ResponseRecorder {
			request := httptest.NewRequest(http.MethodGet, "/api/secure", http.NoBody)
			request.Host = host
			answer := httptest.NewRecorder()
			router.ServeHTTP(answer, request)
			return answer
		}
		foreign := get("attacker.example.org")
		require.Equal(t, http.StatusForbidden, foreign.Code, surface)
		require.Contains(t, foreign.Body.String(), string(user.AccessHostNotAllowed))
		require.Equal(t, http.StatusOK, get("192.0.2.10:3552").Code, surface)
	}
	// Local sign-in is bound to a cookie of the host and stays independent of the name.
	svc.config.AuthMode = "local"
	request := httptest.NewRequest(http.MethodGet, "/api/secure", http.NoBody)
	request.Host = "other.example.org"
	request.Header.Set(middleware.HeaderApiKey, "example")
	answer := httptest.NewRecorder()
	modeTestRouter(t, svc, "echo", false).ServeHTTP(answer, request)
	require.Equal(t, http.StatusUnauthorized, answer.Code)
	require.NotContains(t, answer.Body.String(), string(user.AccessHostNotAllowed))
}
