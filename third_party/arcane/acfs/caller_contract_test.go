// Source: docklet-next/docs/design/acfs-readoption.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original contract tests for the operations Docklet callers rely on, on Root with
// the options callers pass; the same assertions passed on v0.6.2 package functions.

package acfs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	acfstypes "go.getarcane.app/acfs/types"
)

func TestCallerContractStatAndSymlinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ctx := t.Context()
	contractFile(t, filepath.Join(root, "dir", "target.txt"), "x", 0o640)
	if err := os.Symlink("dir/target.txt", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}

	lstat, err := (Root{Path: root}).Stat(ctx, "/link", acfstypes.StatOptions{})
	if err != nil || !lstat.IsSymlink || lstat.Path != "/link" {
		t.Fatalf("Stat(link, false) = %+v, %v; want the link itself", lstat, err)
	}
	followed, err := (Root{Path: root}).Stat(ctx, "/link", acfstypes.StatOptions{FollowFinal: true})
	if err != nil || followed.IsSymlink || followed.Path != "/dir/target.txt" || followed.Size != 1 {
		t.Fatalf("Stat(link, true) = %+v, %v; want the resolved target", followed, err)
	}
	if exists, err := (Root{Path: root}).Exists(ctx, "/dangling"); err != nil || !exists {
		t.Fatalf("Exists(dangling) = %v, %v; want true, nil", exists, err)
	}
	if _, err := (Root{Path: root}).Stat(ctx, "/dangling", acfstypes.StatOptions{FollowFinal: true}); err == nil {
		t.Fatal("Stat(dangling, true) succeeded, want an error")
	}
}

func TestCallerContractEnumerationIsUnbounded(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ctx := t.Context()
	const count = 1100
	for index := range count {
		contractFile(t, filepath.Join(root, "many", fmt.Sprintf("f%04d", index)), "", 0o600)
	}
	listed := 0
	if _, err := (Root{Path: root}).ListEach(ctx, "/many", acfstypes.ListOptions{}, func(acfstypes.Entry) error { listed++; return nil }); err != nil || listed != count {
		t.Fatalf("ListEach visited %d, %v; want %d", listed, err, count)
	}
	entries, err := (Root{Path: root}).List(ctx, "/many")
	if err != nil || len(entries) != count {
		t.Fatalf("List returned %d, %v; want %d", len(entries), err, count)
	}
	walked := 0
	if _, err := (Root{Path: root}).Walk(ctx, "/", acfstypes.WalkOptions{}, func(acfstypes.Entry) error { walked++; return nil }); err != nil || walked != count+1 {
		t.Fatalf("Walk visited %d, %v; want %d", walked, err, count+1)
	}
	result, err := (Root{Path: root}).Walk(ctx, "/", acfstypes.WalkOptions{MaxEntries: 10}, func(acfstypes.Entry) error { return nil })
	if err != nil || !result.Truncated || result.Count != 10 {
		t.Fatalf("WalkBounded = %+v, %v; want 10 entries and truncated", result, err)
	}
}

func TestCallerContractMutations(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ctx := t.Context()
	contractFile(t, filepath.Join(root, "file"), "content", 0o644)

	if err := (Root{Path: root}).Remove(ctx, "/missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Remove(missing) = %v, want ErrNotExist", err)
	}
	if err := (Root{Path: root}).RemoveAll(ctx, "/missing"); err != nil {
		t.Fatalf("RemoveAll(missing) = %v, want nil", err)
	}
	if err := (Root{Path: root}).MkdirAll(ctx, "/file/child", 0o755); err == nil {
		t.Fatal("MkdirAll below a file succeeded, want an error")
	}
	if err := (Root{Path: root}).MkdirAll(ctx, "/a/b/c", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (Root{Path: root}).MkdirAll(ctx, "/a/b/c", 0o755); err != nil {
		t.Fatalf("MkdirAll(existing) = %v, want nil", err)
	}
	if err := (Root{Path: root}).Write(ctx, "/a/new", []byte("x"), WriteOptions{Mode: 0o640}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, "a", "new")); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("Write mode = %v, %v; want 0640", info.Mode(), err)
	}
	if err := (Root{Path: root}).WriteAt(ctx, "/file", 7, []byte("+tail")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "file")); string(got) != "content+tail" {
		t.Fatalf("WriteAt content = %q", got)
	}
	if _, err := (Root{Path: root}).WriteFrom(ctx, "/short", strings.NewReader("ab"), WriteFromOptions{Size: 3, Mode: 0o600}); !errors.Is(err, ErrSizeMismatch) {
		t.Fatalf("WriteFrom(short input) = %v, want ErrSizeMismatch", err)
	}
	if exists, _ := (Root{Path: root}).Exists(ctx, "/short"); exists {
		t.Fatal("WriteFrom published a short input")
	}
	if n, err := (Root{Path: root}).WriteFrom(ctx, "/exact", strings.NewReader("abc"), WriteFromOptions{Size: 3, Mode: 0o600}); err != nil || n != 3 {
		t.Fatalf("WriteFrom(exact) = %d, %v", n, err)
	}
	if err := (Root{Path: root}).Rename(ctx, "/exact", "/a/b"); err == nil {
		t.Fatal("Rename onto a non-empty directory succeeded, want an error")
	}
	if err := (Root{Path: root}).Write(ctx, "/.acfs-write-x", []byte("x"), WriteOptions{Mode: 0o600}); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("Write(reserved name) = %v, want ErrInvalidPath", err)
	}
}

func TestCallerContractReads(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ctx := t.Context()
	contractFile(t, filepath.Join(root, "file"), "0123456789", 0o600)

	limited, limitedSize, err := (Root{Path: root}).OpenRead(ctx, "/file", 4)
	if err != nil || limitedSize != 4 {
		t.Fatalf("OpenRead(limit 4) = %d, %v; want 4 bytes", limitedSize, err)
	}
	head, _ := io.ReadAll(limited)
	_ = limited.Close()
	if string(head) != "0123" {
		t.Fatalf("OpenRead(limit 4) content = %q, want 0123", head)
	}
	reader, size, err := (Root{Path: root}).OpenRead(ctx, "/file", 10)
	if err != nil || size != 10 {
		t.Fatalf("OpenRead = %d, %v", size, err)
	}
	data, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(data) != "0123456789" {
		t.Fatalf("OpenRead content = %q, %v", data, err)
	}
	seeker, _, err := (Root{Path: root}).OpenReadSeek(ctx, "/file")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = seeker.Close() }()
	if _, err := seeker.Seek(5, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if tail, _ := io.ReadAll(seeker); string(tail) != "56789" {
		t.Fatalf("OpenReadSeek tail = %q", tail)
	}
	var buffer bytes.Buffer
	if n, err := (Root{Path: root}).ReadTo(ctx, "/file", &buffer, 10); err != nil || n != 10 {
		t.Fatalf("ReadTo = %d, %v", n, err)
	}
	if logical, err := (Root{Path: root}).LogicalPath(filepath.Join(root, "x", "..", "y")); err != nil || logical != "/y" {
		t.Fatalf("LogicalPath lexical = %q, %v; want /y", logical, err)
	}
}

func TestCallerContractApplyUsesStagingRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	staging := t.TempDir()
	contractFile(t, filepath.Join(staging, "staged"), "created", 0o600)
	manifest := acfstypes.ApplyManifest{
		Version: acfstypes.ProtocolVersion,
		Changes: []acfstypes.ApplyChange{
			{Operation: acfstypes.ApplyCreateFile, Path: "/created", StagedName: "staged", Size: 7},
			{Operation: acfstypes.ApplyDelete, Path: "/missing"},
		},
	}
	applied, err := (Root{Path: root}).Apply(t.Context(), (Root{Path: staging}), manifest)
	var applyErr *acfstypes.ApplyError
	if applied != 1 || !errors.As(err, &applyErr) || applyErr.Index != 1 {
		t.Fatalf("Apply = %d, %v; want 1 applied and failure at change 1", applied, err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "created")); string(got) != "created" {
		t.Fatalf("Apply content = %q", got)
	}
}

func contractFile(t *testing.T, filename, contents string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
}
