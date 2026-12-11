// Source: docklet-next/docs/design/image-versions-and-variable-updates.md
// Revision: fe164fe9fa4926915063cc6f0b0c9848c71ef21a
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 proof for interpolation source ownership under linked stack directories.

//go:build unix

package projects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// An owned .env stays the stack's own input when the stack directory is reached
// through a link; a linked .env never counts as owned.
func TestEnvSourceOwnershipUnderLinkedStackDirectory(t *testing.T) {
	for _, linkedEnv := range []bool{false, true} {
		real := filepath.Join(t.TempDir(), "stack")
		require.NoError(t, os.MkdirAll(real, 0o755))
		env := filepath.Join(real, ".env")
		if linkedEnv {
			target := filepath.Join(t.TempDir(), "values.env")
			require.NoError(t, os.WriteFile(target, []byte("V=1\n"), 0o600))
			require.NoError(t, os.Symlink(target, env))
		} else {
			require.NoError(t, os.WriteFile(env, []byte("V=1\n"), 0o600))
		}
		linked := filepath.Join(t.TempDir(), "linked")
		require.NoError(t, os.Symlink(real, linked))
		loader := NewEnvLoader(filepath.Dir(linked), linked, false)
		_, _, err := loader.loadConventionalEnvironment(t.Context())
		require.NoError(t, err)
		owned := loader.sources["V"] != "" && !strings.HasPrefix(loader.sources["V"], "external:")
		require.Equal(t, !linkedEnv, owned, "linked env=%v source=%q", linkedEnv, loader.sources["V"])
	}
}
