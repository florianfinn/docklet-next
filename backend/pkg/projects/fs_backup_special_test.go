// Source: docklet-next/docs/design/acfs-readoption.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original regression test for special files in a scoped project backup (#713).

package projects

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A FIFO inside a backed-up directory must neither block the backup nor the rollback.
func TestScopedBackupWithNestedFIFOCompletesAndRestores(t *testing.T) {
	t.Parallel()

	projectDir := t.TempDir()
	dataDir := filepath.Join(projectDir, "data", "nested")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "config.txt"), []byte("original\n"), 0o640))
	require.NoError(t, syscall.Mkfifo(filepath.Join(dataDir, "pipe"), 0o600))

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	var backup *ProjectUpdateBackup
	go func() {
		var err error
		backup, err = BackupProjectUpdateScope(ctx, projectDir, t.TempDir(), ProjectUpdateBackupScope{Paths: []string{"data"}})
		if err == nil {
			require.NoError(t, os.WriteFile(filepath.Join(dataDir, "config.txt"), []byte("changed\n"), 0o640))
			err = RestoreProjectUpdateBackup(ctx, projectDir, backup)
		}
		done <- err
	}()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(15 * time.Second):
		t.Fatal("scoped backup or restore blocked on a FIFO")
	}

	content, err := os.ReadFile(filepath.Join(dataDir, "config.txt"))
	require.NoError(t, err)
	require.Equal(t, "original\n", string(content))
	info, err := os.Stat(filepath.Join(dataDir, "config.txt"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	pipe, err := os.Lstat(filepath.Join(dataDir, "pipe"))
	require.NoError(t, err)
	require.NotZero(t, pipe.Mode()&os.ModeNamedPipe, "restore must keep the FIFO in place")
}
