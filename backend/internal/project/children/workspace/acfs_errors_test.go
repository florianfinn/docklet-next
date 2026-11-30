// Source: docklet-next/docs/design/acfs-readoption.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original mapping tests for errors produced by the re-adopted acfs (#713).

package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/types/project"
	workspacetypes "github.com/florianfinn/docklet-next/types/workspace"
	"go.getarcane.app/acfs"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/config"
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
		{"rename directory onto a non-empty directory", (acfs.Root{Path: root}).Rename(ctx, "/empty", "/full"), common.ErrProjectWorkspaceConflict},
		{"rename file onto an empty directory", (acfs.Root{Path: root}).Rename(ctx, "/other", "/empty"), common.ErrProjectWorkspaceConflict},
		{"write below an escaping directory symlink", (acfs.Root{Path: root}).Write(ctx, "/escape/x", []byte("x"), acfs.WriteOptions{Mode: 0o644}), common.ErrProjectWorkspaceForbidden},
		{"in-place write onto an escaping symlink", (acfs.Root{Path: root}).Write(ctx, "/escape", []byte("x"), acfs.WriteOptions{Mode: 0o644, InPlace: true}), common.ErrProjectWorkspaceForbidden},
		{"read a FIFO", func() error { _, err := (acfs.Root{Path: root}).ReadFile(ctx, "/pipe"); return err }(), common.ErrProjectWorkspaceBadRequest},
		{"write onto a directory", (acfs.Root{Path: root}).Write(ctx, "/empty", []byte("x"), acfs.WriteOptions{Mode: 0o644, InPlace: true}), common.ErrProjectWorkspaceBadRequest},
		{"staged file replaced during a write", fmt.Errorf("write: %w", acfs.ErrReplaced), common.ErrProjectWorkspaceBadRequest},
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

func testWorkspaceService() *Service {
	return New(&config.Config{ProjectWorkspaceMaxDepth: 10, ProjectWorkspaceMaxEntries: 1000, ProjectWorkspaceMaxFileSizeMB: 1})
}

// The service reads FIFOs through its read classifier without blocking: File marks
// them special without opening them, Download reports an error.
func TestWorkspaceReadsOfAFIFODoNotBlock(t *testing.T) {
	t.Parallel()
	projectPath := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(projectPath, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := testWorkspaceService()
	done := make(chan struct{})
	go func() {
		defer close(done)
		content, err := svc.File(t.Context(), projectPath, "", "pipe")
		if err != nil || content.ReadOnlyReason != workspacetypes.FileReadOnlySpecial {
			t.Errorf("File(FIFO) = %+v, %v; want read-only special", content, err)
		}
		if reader, _, _, err := svc.Download(t.Context(), projectPath, "", "pipe"); err == nil {
			_ = reader.Close()
			t.Error("Download(FIFO) succeeded, want an error")
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("workspace read blocked on a FIFO")
	}
}

// A manifest whose second change fails leaves the project as it was: the service
// restores the scoped backup it took through acfs, bytes and modes included.
func TestWorkspaceApplyRollsBackAPartialManifest(t *testing.T) {
	t.Parallel()
	projectsDirectory := t.TempDir()
	projectPath := filepath.Join(projectsDirectory, "app")
	data := filepath.Join(projectPath, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(data, "settings.txt")
	if err := os.WriteFile(target, []byte("original\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o640); err != nil {
		t.Fatal(err)
	}
	upload := 0
	manifest := project.WorkspaceUpdateManifest{FileChanges: []project.WorkspaceFileChange{
		{Operation: project.FileOpUpdateFile, RelativePath: "data/settings.txt", UploadIndex: &upload},
		{Operation: project.FileOpDelete, RelativePath: "data/missing.txt"},
	}}
	err := testWorkspaceService().Apply(t.Context(), projectsDirectory, projectPath, "", manifest, map[int][]byte{0: []byte("changed\n")})
	if err == nil {
		t.Fatal("Apply with a failing second change succeeded")
	}
	content, readErr := os.ReadFile(target)
	info, statErr := os.Stat(target)
	if readErr != nil || statErr != nil || string(content) != "original\n" || info.Mode().Perm() != 0o640 {
		t.Fatalf("after rollback: content=%q mode=%v errs=%v/%v; want original 0640", content, info.Mode(), readErr, statErr)
	}
	entries, err := os.ReadDir(projectsDirectory)
	if err != nil || len(entries) != 1 {
		t.Fatalf("projects directory after rollback: %v %v; want only the project", entries, err)
	}
}
