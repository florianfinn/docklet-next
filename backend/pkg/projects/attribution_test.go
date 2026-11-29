// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original attribution refusal and recorded-file mode regression coverage.

package projects

import (
	"bytes"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"log/slog"
	"testing"
)

func TestRecordedAttributionCachesFailureAndKeepsReadFallback(t *testing.T) {
	for _, failure := range []error{errors.New("raw-docker-sentinel"), context.DeadlineExceeded} {
		t.Run(recordedListingErrorClass(failure), func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
			t.Cleanup(func() { slog.SetDefault(previous) })
			calls := 0
			ctx := WithComposeContainerLabels(t.Context(), func(context.Context) ([]map[string]string, error) { calls++; return nil, failure })
			for range 2 {
				err := RequireRecordedAttribution(ctx)
				var safe *SafeLoadError
				require.ErrorAs(t, err, &safe)
				require.Equal(t, "compose.env-attribution-unavailable", safe.Problem.Reason)
				require.NotContains(t, err.Error(), "raw-docker-sentinel")
			}
			root := t.TempDir()
			input, err := ResolveComposeInputs(ctx, root, root, false)
			require.NoError(t, err)
			require.Equal(t, "none", input.State)
			require.Equal(t, 1, calls)
			require.NotContains(t, logs.String(), "raw-docker-sentinel")
		})
	}
}
