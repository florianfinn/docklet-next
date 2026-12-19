// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 honest unreadable self-update reasons.

package selfupdate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// BE1.5: a Compose input Docklet cannot read is update.self-file-unreadable;
// a missing input, a symlink and a loader error stay the layout refusal.
func TestReplayUnreadableInputsAreNotLayout(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	for _, tc := range []struct {
		name, code string
		mutate     func(t *testing.T, r *Replay)
	}{
		{"env EACCES", CodeFileUnreadable, func(t *testing.T, r *Replay) { lock(t, r.EnvFile, 0) }},
		{"compose read EACCES", CodeFileUnreadable, func(t *testing.T, r *Replay) { lock(t, r.ConfigFiles[0], 0) }},
		{"unsearchable parent", CodeFileUnreadable, func(t *testing.T, r *Replay) {
			dir := filepath.Join(r.WorkingDir, "deploy")
			require.NoError(t, os.Mkdir(dir, 0o700))
			file := filepath.Join(dir, "compose.yaml")
			raw, err := os.ReadFile(r.ConfigFiles[0])
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(file, raw, 0o640))
			r.ConfigFiles = []string{file}
			lock(t, dir, 0)
		}},
		{"symlink env", CodeLayout, func(t *testing.T, r *Replay) {
			require.NoError(t, os.Rename(r.EnvFile, r.EnvFile+".real"))
			require.NoError(t, os.Symlink(r.EnvFile+".real", r.EnvFile))
		}},
		{"missing env", CodeLayout, func(t *testing.T, r *Replay) { require.NoError(t, os.Remove(r.EnvFile)) }},
		{"loader error", CodeLayout, func(t *testing.T, r *Replay) {
			require.NoError(t, os.WriteFile(r.ConfigFiles[0], []byte("services:\n  hub:\n    image: [unclosed\n"), 0o640))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := replayFixture(t)
			tc.mutate(t, &r)
			_, err := r.DryRun(t.Context())
			require.True(t, HasCode(err, tc.code), "want %s, got %v", tc.code, err)
		})
	}
}

// BE1.6: the helper records the unreadable code, the observer settles with it, and a
// settled unreadable refusal is not remembered: the same container is eligible again.
func TestUnreadableRefusalSettlesAndIsNotRemembered(t *testing.T) {
	op := Operation{Role: "hub", Phase: "settled", Outcome: "failed-pre-effect", Code: CodeFileUnreadable, OldContainerID: "example-container"}
	require.False(t, op.RefusedHubLayout("example-container"), "a fixed permission must make the container eligible again")
	op.Code = CodeLayout
	require.True(t, op.RefusedHubLayout("example-container"), "the layout refusal stays remembered")
}

func lock(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(path, mode))
	t.Cleanup(func() { _ = os.Chmod(path, info.Mode().Perm()) })
}
