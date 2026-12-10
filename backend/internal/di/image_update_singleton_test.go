// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original structural guard that one image update service per process holds the install stamps.

package di

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Stack checks and verified lifecycles share install stamps in memory, so the
// hub, Direct and Edge processes must build exactly one ImageUpdateService: the
// Fx provider registered in di.go. Any other production constructor call fails.
func TestImageUpdateServiceHasOneProductionConstructor(t *testing.T) {
	var uses []string
	require.NoError(t, filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if n := strings.Count(string(src), "NewImageUpdateService"); n > 0 && !strings.HasSuffix(path, filepath.Join("imageupdate", "service.go")) {
			for range n {
				uses = append(uses, filepath.ToSlash(path))
			}
		}
		return nil
	}))
	require.Equal(t, []string{"../di/di.go"}, uses)
}
