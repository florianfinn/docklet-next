// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original operation retry and store transition proof; #747 single retry of a failed read.

package identity

import (
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
)

const (
	infoContainerd = `{"OSType":"linux","Architecture":"x86_64","DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]}`
	infoClassic    = `{"OSType":"linux","Architecture":"x86_64","DriverStatus":[]}`
	infoFailure    = ""
)

// Each operation reads Info once and retries only a failed read once (#747).
// Nested checks reuse the final result and never read again.
func TestProvenanceOperationRetryAndStoreChange(t *testing.T) {
	previous := infoRetryDelay
	infoRetryDelay = 0
	t.Cleanup(func() { infoRetryDelay = previous })
	responses := []string{infoFailure, infoContainerd, infoClassic, infoFailure, infoFailure, infoContainerd}
	calls := 0
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := responses[calls]
		calls++
		w.Header().Set("Content-Type", "application/json")
		if body == infoFailure {
			http.Error(w, "unavailable", 500)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(daemon.Close)
	c, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.53"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	for _, step := range []struct {
		calls    int
		required bool
		platform bool
	}{
		{calls: 2, required: true, platform: true},   // transient failure, retry succeeds
		{calls: 3, required: false, platform: true},  // classic store, no retry
		{calls: 5, required: false, platform: false}, // failure persists after one retry
		{calls: 6, required: true, platform: true},   // a later operation reads again
	} {
		ctx := BeginOperation(t.Context(), c)
		for range 2 {
			require.Equal(t, !step.required, RegistrySource(ctx, c, image.InspectResponse{}, true))
			_, err := daemonPlatform(ctx, c, image.InspectResponse{})
			require.Equal(t, step.platform, err == nil)
		}
		require.Equal(t, step.calls, calls, "one Info per operation plus one retry after a failure")
	}
}
