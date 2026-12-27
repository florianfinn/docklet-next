// Source: docklet-next/docs/design/runtime-control.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original order between stacks that share a Compose project name.

package projects

import (
	"cmp"
	"errors"
	"os"
	"time"
)

// StackClaim is what decides which of several stacks with one Compose name shows its containers.
type StackClaim struct {
	// Recorded marks a stack whose Compose name was read, not derived from its folder.
	Recorded  bool
	ID        string
	Path      string
	CreatedAt time.Time
}

// Before reports whether a comes first: a recorded name before a derived one, a stack whose folder exists
// before a left-over record of a moved one, then the older stack. A stack that appears later never takes the containers of a running one.
func (a StackClaim) Before(b StackClaim) bool {
	if a.Recorded != b.Recorded {
		return a.Recorded
	}
	if goneA, goneB := FolderGone(a.Path), FolderGone(b.Path); goneA != goneB {
		return goneB
	}
	return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID)) < 0
}

// FolderGone reports a known stack folder that does not exist. It was moved or deleted, or its share is
// not mounted.
func FolderGone(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}
