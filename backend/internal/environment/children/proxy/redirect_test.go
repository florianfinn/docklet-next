// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proof that hub requests and restarts stay at the stored agent address.

package proxy

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDirectAgentCannotRedirectHubRequests(t *testing.T) {
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer other.Close()
	agent := httptest.NewServer(http.RedirectHandler(other.URL+"/taken", http.StatusTemporaryRedirect))
	defer agent.Close()
	service := New(nil, &http.Client{}, nil, nil)
	target := &Target{id: "example", targetURL: agent.URL, accessToken: new("example-token")}

	_, _ = service.Execute(t.Context(), target, http.MethodPost, "/api/environments/0/images/pull", []byte(`{}`))
	answer, err := service.ExecuteRestart(t.Context(), target, false)
	require.NoError(t, err)
	require.Equal(t, http.StatusTemporaryRedirect, answer.StatusCode)
	require.Zero(t, reached.Load())
}
