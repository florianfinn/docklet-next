// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original operation retry and store transition proof.

package identity

import (
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProvenanceOperationRetryAndStoreChange(t *testing.T) {
	calls := 0
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		switch calls {
		case 1:
			http.Error(w, "unavailable", 500)
		case 3:
			_, _ = w.Write([]byte(`{"DriverStatus":[]}`))
		default:
			_, _ = w.Write([]byte(`{"DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]}`))
		}
	}))
	t.Cleanup(daemon.Close)
	c, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.53"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	for i, want := range []bool{true, false, true, false} {
		ctx := BeginOperation(t.Context(), c)
		for range 2 {
			require.Equal(t, want, RegistrySource(ctx, c, image.InspectResponse{}, true))
		}
		require.Equal(t, i+1, calls, "exactly one Info per operation, including failure")
	}
}
