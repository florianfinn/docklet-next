// Source: docklet-next/issues/651
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original regression tests for content-only in-place writes and strict chmod failures.

package acfs

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	acfstypes "go.getarcane.app/acfs/types"
)

// These tests replace the package chmod seam, so none of them may run in parallel.

func countChmods(t *testing.T) *int {
	t.Helper()
	calls := 0
	previous := chmodFile
	chmodFile = func(f *os.File, mode os.FileMode) error { calls++; return previous(f, mode) }
	t.Cleanup(func() { chmodFile = previous })
	return &calls
}

func failChmods(t *testing.T, err error) {
	t.Helper()
	previous := chmodFile
	chmodFile = func(*os.File, os.FileMode) error { return err }
	t.Cleanup(func() { chmodFile = previous })
}

func TestInPlaceWriteChmodsOnlyWhenModeDiffers(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "compose.yaml")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o674); err != nil {
		t.Fatal(err)
	}
	calls := countChmods(t)

	ctx := context.Background()
	r := Root{Path: root}
	if err := r.Write(ctx, "/compose.yaml", []byte("new content"), WriteOptions{Mode: 0o674, InPlace: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "new content" || *calls != 0 {
		t.Fatalf("content-only write: contents=%q chmod calls=%d, want new content and 0", got, *calls)
	}
	if err := r.Write(ctx, "/compose.yaml", []byte("newer"), WriteOptions{Mode: 0o640, InPlace: true}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o640 || *calls != 1 {
		t.Fatalf("mode change: mode=%v err=%v chmod calls=%d, want 0640 and 1", info.Mode().Perm(), err, *calls)
	}
}

func TestInPlaceWriteKeepsExistingSpecialBitsWithoutChmod(t *testing.T) {
	root := t.TempDir()
	calls := countChmods(t)
	ctx := context.Background()
	cases := []struct {
		name    string
		special os.FileMode
		perm    os.FileMode
		content string
	}{
		{"sticky-changed", os.ModeSticky, 0o664, "new"},
		{"setuid-changed", os.ModeSetuid, 0o764, "new"},
		{"setgid-changed", os.ModeSetgid, 0o2774 & os.ModePerm, "new"},
		{"setuid-identical", os.ModeSetuid, 0o764, "old"},
		// Read-only for the owner: an identical restore must return before opening for write.
		{"sticky-identical-readonly", os.ModeSticky, 0o444, "old"},
	}
	for _, tc := range cases {
		target := filepath.Join(root, tc.name)
		if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(target, tc.perm|tc.special); err != nil {
			t.Fatal(err)
		}
		before, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := (Root{Path: root}).Write(ctx, "/"+tc.name, []byte(tc.content), WriteOptions{Mode: tc.perm, InPlace: true}); err != nil || *calls != 0 {
			t.Fatalf("%s: err=%v chmod calls=%d, want nil and 0", tc.name, err, *calls)
		}
		after, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(target); string(got) != tc.content {
			t.Fatalf("%s: contents=%q, want %q", tc.name, got, tc.content)
		}
		// The kernel itself clears set-ID bits when an unprivileged process writes
		// content, so mode equality is asserted for sticky and identical cases only.
		keepsMode := tc.special == os.ModeSticky || tc.content == "old"
		if (keepsMode && after.Mode() != before.Mode()) || !os.SameFile(before, after) {
			t.Fatalf("%s: mode %v → %v or inode changed, want both kept", tc.name, before.Mode(), after.Mode())
		}
		if tc.content == "old" && !after.ModTime().Equal(before.ModTime()) {
			t.Fatalf("%s: identical write changed mtime", tc.name)
		}
	}
}

func TestInPlaceWriteChmodsForMissingRequestedSpecialBit(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "script")
	if err := os.WriteFile(target, []byte("old"), 0o775); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o775); err != nil {
		t.Fatal(err)
	}
	calls := countChmods(t)
	if err := (Root{Path: root}).Write(context.Background(), "/script", []byte("old"), WriteOptions{Mode: 0o775 | os.ModeSetgid, InPlace: true}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil || *calls != 1 || info.Mode()&os.ModeSetgid == 0 {
		t.Fatalf("requested setgid: mode=%v err=%v chmod calls=%d, want setgid and 1 call", info.Mode(), err, *calls)
	}
}

func TestChmodFailuresAreReturned(t *testing.T) {
	for _, failure := range []error{fs.ErrPermission, errors.ErrUnsupported} {
		t.Run(failure.Error(), func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			r := Root{Path: root}
			if err := os.WriteFile(filepath.Join(root, "inplace"), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "atomic"), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			staging := t.TempDir()
			if err := os.WriteFile(filepath.Join(staging, "staged"), []byte("created"), 0o600); err != nil {
				t.Fatal(err)
			}
			failChmods(t, failure)

			if err := r.Write(ctx, "/inplace", []byte("new"), WriteOptions{Mode: 0o600, InPlace: true}); !errors.Is(err, failure) {
				t.Fatalf("in-place write: err=%v, want %v", err, failure)
			}
			if err := r.Write(ctx, "/atomic", []byte("new"), WriteOptions{Mode: 0o600}); !errors.Is(err, failure) {
				t.Fatalf("atomic write: err=%v, want %v", err, failure)
			}
			if got, _ := os.ReadFile(filepath.Join(root, "atomic")); string(got) != "old" {
				t.Fatalf("atomic write published %q after a failed chmod", got)
			}
			if _, err := r.WriteFrom(ctx, "/from", bytes.NewReader([]byte("new")), WriteFromOptions{Size: 3, Mode: 0o600}); !errors.Is(err, failure) {
				t.Fatalf("WriteFrom: err=%v, want %v", err, failure)
			}
			if _, err := os.Lstat(filepath.Join(root, "from")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("WriteFrom published after a failed chmod: %v", err)
			}
			manifest := acfstypes.ApplyManifest{
				Version: acfstypes.ProtocolVersion,
				Changes: []acfstypes.ApplyChange{{Operation: acfstypes.ApplyCreateFile, Path: "/created", StagedName: "staged", Size: 7}},
			}
			applied, err := r.Apply(ctx, Root{Path: staging}, manifest)
			var applyErr *acfstypes.ApplyError
			if !errors.Is(err, failure) || applied != 0 || !errors.As(err, &applyErr) || applyErr.Index != 0 {
				t.Fatalf("Apply: applied=%d err=%v, want 0 and %v at change 0", applied, err, failure)
			}
			if _, err := os.Lstat(filepath.Join(root, "created")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("Apply published after a failed chmod: %v", err)
			}
			entries, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if entry.Name() != "inplace" && entry.Name() != "atomic" {
					t.Fatalf("leftover entry %q after failed chmods", entry.Name())
				}
			}
		})
	}
}
