// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proof that a redirecting agent address is reported and not followed.

package health

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProbeNamesARedirectInsteadOfFollowingIt(t *testing.T) {
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer final.Close()
	first := httptest.NewServer(http.RedirectHandler(final.URL+"/api/health?private=1", http.StatusPermanentRedirect))
	defer first.Close()
	service := New(&http.Client{}, nil)

	status, err := service.Probe(t.Context(), "example", first.URL, false, false)
	require.Equal(t, "error", status)
	require.ErrorContains(t, err, final.URL)
	require.NotContains(t, err.Error(), "private")

	status, err = service.Probe(t.Context(), "example", final.URL, false, false)
	require.NoError(t, err)
	require.Equal(t, "online", status)
}
