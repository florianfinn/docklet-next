// Source: docklet-next/issues/880
// Revision: 98177ab6da1e2f1d9b34e319b515b3700b0fd60b
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original #880 follow-up: the update dialog's own reads name an unreadable env_file.

package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	imageDTO "github.com/florianfinn/docklet-next/types/image"
	"github.com/stretchr/testify/require"
)

// The baseline and eligibility reads the update dialog makes before a send name an
// env_file Docklet cannot read: beside the stack relative to the projects directory,
// inside the stack as an env file of this stack, stack-relative.
func TestUpdateReadsNameUnreadableEnvFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	for _, tc := range []struct {
		name string
		path func(f *lifecycleFixture) string
		want imageDTO.Unreadable
	}{
		{"beside", func(f *lifecycleFixture) string { return filepath.Join(f.root, "shared.env") }, imageDTO.Unreadable{Kind: "beside-stack", File: "shared.env"}},
		{"inside", func(f *lifecycleFixture) string { return filepath.Join(f.project.Path, "service.env") }, imageDTO.Unreadable{Kind: "recorded-input", File: "service.env"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			ctx, _, _, _ := besideLifecycle(t, f)
			lockLifecycleFile(t, tc.path(f))
			_, err := f.service.ImageBaselineStatus(ctx, f.project.ID, f.registration)
			require.Equal(t, &tc.want, lifecycleUnreadableDetail(t, err), "baseline")
			_, err = f.service.ImageUpdateEligibility(ctx, f.project.ID)
			require.Equal(t, &tc.want, lifecycleUnreadableDetail(t, err), "eligibility")
		})
	}
}

// Only a permission failure on a file inside the projects directory is named; other
// load failures and files elsewhere keep the generic snapshot-unavailable refusal.
func TestLifecycleLoadUnreadableClassification(t *testing.T) {
	root := t.TempDir()
	stack := filepath.Join(root, "example-stack")
	denied := func(path string) error {
		return errors.Join(errors.New("loading env file"), &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission})
	}
	require.Equal(t, &imageDTO.Unreadable{Kind: "recorded-input", File: "env/app.env"}, lifecycleUnreadableDetail(t, lifecycleLoadFailure(root, stack, denied(filepath.Join(stack, "env", "app.env")))))
	require.Equal(t, &imageDTO.Unreadable{Kind: "beside-stack", File: "shared.env"}, lifecycleUnreadableDetail(t, lifecycleLoadFailure(root, stack, denied(filepath.Join(root, "shared.env")))))
	for _, err := range []error{
		denied(filepath.Join(t.TempDir(), "elsewhere.env")),
		&fs.PathError{Op: "open", Path: filepath.Join(stack, "missing.env"), Err: fs.ErrNotExist},
		errors.New("invalid compose model"),
	} {
		problem, ok := errors.AsType[*imageDTO.OperationError](lifecycleLoadFailure(root, stack, err))
		require.True(t, ok)
		require.Equal(t, "update.snapshot-unavailable", problem.Problem.Code)
		require.Nil(t, problem.Problem.Unreadable, "%v", err)
	}
}
