// Source: docklet-next/docs/design/storage-workspace.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original rollback test for a workspace save that a shutdown interrupts.

package workspace

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/florianfinn/docklet-next/types/project"
)

// endingContext ends after a number of checks, so every interruption point of a save is reached.
type endingContext struct {
	context.Context
	end  context.CancelFunc
	left atomic.Int64
}

func (c *endingContext) Err() error {
	if c.left.Add(-1) < 0 {
		c.end()
	}
	return c.Context.Err()
}

func (c *endingContext) Done() <-chan struct{} {
	_ = c.Err()
	return c.Context.Done()
}

func TestWorkspaceApplyRollsBackDuringShutdown(t *testing.T) {
	t.Parallel()
	for checks := int64(0); ; checks++ {
		root := t.TempDir()
		kept := filepath.Join(root, "app", "data", "kept.txt")
		if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(kept, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		inner, end := context.WithCancel(t.Context())
		ctx := &endingContext{Context: inner, end: end}
		ctx.left.Store(checks)
		manifest := project.WorkspaceUpdateManifest{FileChanges: []project.WorkspaceFileChange{
			{Operation: project.FileOpDelete, RelativePath: "data", Recursive: true},
			{Operation: project.FileOpDelete, RelativePath: "missing.txt"},
		}}
		if err := testWorkspaceService().Apply(ctx, root, filepath.Join(root, "app"), "", manifest, nil); err == nil {
			t.Fatal("a save with a failing change succeeded")
		}
		ended := inner.Err() != nil
		end()
		if content, err := os.ReadFile(kept); err != nil || string(content) != "original" {
			t.Fatalf("after an interruption at check %d: %q %v", checks, content, err)
		}
		if !ended {
			break
		}
	}
}
