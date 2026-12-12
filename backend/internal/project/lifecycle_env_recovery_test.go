// Source: docklet-next/issues/849
// Revision: e3fc2d38c725872e9a184209391a78c33c05d3ba
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original automatic recovery proof after a failed .env rewrite.

package project

import (
	"context"
	"errors"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/stability/stabilitytest"
)

// A failed deploy after the .env rewrite must restore the old .env (or remove a
// created one) through the still-open path guard and redeploy.
func TestEnvRewriteAutomaticRecovery(t *testing.T) {
	for _, env := range []string{"TAG=1.0.0\n", ""} {
		t.Run("env="+env, func(t *testing.T) {
			f, _ := envSnapshot(t, "", env, "registry.example.com/app:${TAG:-1.0.0}", "true")
			f.service.UseObservationClock(&stackTestClock{Clock: stabilitytest.NewClock()})
			f.establishBaseline()
			intent := f.intent("version")
			intent.Request.AutoRestore = true
			f.up = func(context.Context, *types.Project) error {
				if f.deploys == 1 {
					return errors.New("synthetic deploy failure")
				}
				return nil
			}
			out := f.wait(f.admit(intent))
			requireStackRecovery(t, out, "restored", "")
		})
	}
}
