// Source: docklet-next/docs/design/acfs-readoption.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original mapping tests for errors produced by the re-adopted acfs (#713).

package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"go.getarcane.app/acfs"

	"github.com/florianfinn/docklet-next/backend/internal/common"
)

func TestWorkspaceErrorsFromRealACFSProducers(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	root := filepath.Join(base, "project")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{root, outside} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	for _, dir := range []string{"empty", "full"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"file", "full/child", "other"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside", filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		err  error
		kind error
	}{
		{"rename directory onto a non-empty directory", acfs.Rename(ctx, root, "/empty", "/full"), common.ErrProjectWorkspaceConflict},
		{"rename file onto an empty directory", acfs.Rename(ctx, root, "/other", "/empty"), common.ErrProjectWorkspaceConflict},
		{"write below an escaping directory symlink", acfs.Write(ctx, root, "/escape/x", []byte("x"), acfs.WriteOptions{Mode: 0o644}), common.ErrProjectWorkspaceForbidden},
		{"in-place write onto an escaping symlink", acfs.Write(ctx, root, "/escape", []byte("x"), acfs.WriteOptions{Mode: 0o644, InPlace: true}), common.ErrProjectWorkspaceForbidden},
		{"read a FIFO", func() error { _, err := acfs.ReadFile(ctx, root, "/pipe"); return err }(), common.ErrProjectWorkspaceBadRequest},
	}
	for _, tc := range cases {
		if tc.err == nil {
			t.Fatalf("%s: acfs returned no error", tc.name)
		}
		if got := WrapProjectWorkspaceError(tc.err); !errors.Is(got, tc.kind) {
			t.Fatalf("%s: %v classified outside %v", tc.name, tc.err, tc.kind)
		}
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("escaping write reached outside the root: %v %v", entries, err)
	}
}
