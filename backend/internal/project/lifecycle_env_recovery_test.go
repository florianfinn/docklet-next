// Source: docklet-next/issues/849
// Revision: e3fc2d38c725872e9a184209391a78c33c05d3ba
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original automatic recovery and guard cleanup proofs for the .env rewrite.

package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/stability/stabilitytest"
	"github.com/stretchr/testify/require"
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

// A path changed between opening and the final identity check is refused, and
// every descriptor opened for it is closed.
func TestEnvPathGuardClosesOnFailedFinalCheck(t *testing.T) {
	root := t.TempDir()
	stack := filepath.Join(root, "stack")
	require.NoError(t, os.Mkdir(stack, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(stack, ".env"), []byte("TAG=1.0.0\n"), 0o644))
	var held []*os.File
	envPathBeforeVerify = func(g *envPathGuard) {
		held = append(held, g.files...)
		require.NoError(t, os.Rename(stack, stack+"-moved"))
		require.NoError(t, os.Mkdir(stack, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(stack, ".env"), []byte("TAG=1.0.0\n"), 0o644))
	}
	t.Cleanup(func() { envPathBeforeVerify = nil })
	g, err := openEnvPath(stack, false)
	require.Error(t, err)
	require.Nil(t, g)
	require.NotEmpty(t, held)
	for _, file := range held {
		_, statErr := file.Stat()
		require.ErrorIs(t, statErr, os.ErrClosed)
	}
}
