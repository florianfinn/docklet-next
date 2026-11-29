// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original non-owner recovery permission regression coverage.

package project

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/stretchr/testify/require"
)

func TestRecordedRecoveryNonOwnerMode(t *testing.T) {
	const fixtureKey = "DOCKLET_TEST_NONOWNER_FILE"
	if prepared := os.Getenv(fixtureKey); prepared != "" {
		require.NotZero(t, os.Geteuid())
		f := newLifecycleFixture(t)
		_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
		require.NoError(t, err)
		path := filepath.Join(f.project.Path, "recovered.env")
		require.NoError(t, os.Rename(prepared, path))
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.NotEqual(t, uint32(os.Geteuid()), info.Sys().(*syscall.Stat_t).Uid)
		desired := *current
		desired.Files = append(append([]life.File{}, current.Files...), life.File{Path: "recovered.env", Present: true, Content: []byte("recovered")})
		require.NoError(t, f.service.lifecycleWrite(t.Context(), f.project, current, &desired, user.Actor{ID: "operator"}))
		info, err = os.Stat(path)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0660), info.Mode().Perm())
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, "recovered", string(content))
		return
	}
	if os.Geteuid() != 0 {
		t.Skip("requires root to provision a differently owned group-writable file and drop privileges")
	}
	dir, err := os.MkdirTemp("", "docklet-nonowner-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	require.NoError(t, os.Chown(dir, 1000, 1000))
	path := filepath.Join(dir, "prepared.env")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0600))
	require.NoError(t, os.Chown(path, 65534, 1000))
	require.NoError(t, os.Chmod(path, 0660))
	executable, err := os.Executable()
	require.NoError(t, err)
	source, err := os.Open(executable)
	require.NoError(t, err)
	childExecutable := filepath.Join(dir, "recovery.test")
	target, err := os.OpenFile(childExecutable, os.O_CREATE|os.O_WRONLY, 0755)
	require.NoError(t, err)
	_, copyErr := io.Copy(target, source)
	require.NoError(t, source.Close())
	require.NoError(t, target.Close())
	require.NoError(t, copyErr)
	command := exec.Command(childExecutable, "-test.run=^TestRecordedRecoveryNonOwnerMode$", "-test.v")
	command.Env = append(os.Environ(), fixtureKey+"="+path)
	command.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 1000, Gid: 1000}}
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	t.Log(string(output))
}
