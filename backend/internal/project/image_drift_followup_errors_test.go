// Source: docklet-next/issues/825
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Typed drift admission and cancellation regression tests.

package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestImageDriftCancellation(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		f := driftFixture(t)
		model, _, err := f.service.loadComposeProjectForProject(t.Context(), f.project, nil)
		require.NoError(t, err)
		var ctx context.Context
		var cancel context.CancelFunc
		if deadline {
			ctx, cancel = context.WithDeadline(t.Context(), time.Unix(1, 0))
		} else {
			ctx, cancel = context.WithCancel(t.Context())
		}
		cancel()
		_, err = f.service.imageDrift(ctx, f.project, model)
		if deadline {
			require.ErrorIs(t, err, context.DeadlineExceeded)
		} else {
			require.ErrorIs(t, err, context.Canceled)
		}
	}
}

func TestImageDriftTypedGuardErrors(t *testing.T) {
	for _, name := range []string{"target", "model", "profile", "scope"} {
		t.Run(name, func(t *testing.T) {
			f := driftFixture(t)
			id, code := f.project.ID, "update.invalid-target"
			var selection []string
			switch name {
			case "target":
				id, code = "missing-project", "update.target-not-found"
			case "model":
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services: [invalid"), 0600))
			case "profile":
				selection = []string{"missing-service"}
			case "scope":
				// SelectServices rejects a missing selection independently of Compose parsing.
				model, _, err := f.service.loadComposeProjectForProject(t.Context(), f.project, nil)
				require.NoError(t, err)
				_, err = f.service.imageDriftAcceptedScope(t.Context(), model, []string{"missing-service"})
				require.Error(t, err)
				lifecycleCode(t, err, code)
				return
			}
			lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), id, selection, nil), code)
		})
	}
}
