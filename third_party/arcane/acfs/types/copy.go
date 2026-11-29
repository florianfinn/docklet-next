// Source: getarcaneapp/kit/acfs/types/copy.go
// Revision: 5abe520b6ee943c939de1bcc09b560138c2973b6
// Retrieved: 2026-11-29
// License: BSD-3-Clause
// Deviations: None

package types

type (
	// CopyOptions configures a directory copy.
	CopyOptions struct {
		// TolerateUnreadable skips files and whole subdirectories that cannot be
		// read because of a permission error, or that vanished mid-walk, instead
		// of aborting the copy. Every other error still aborts.
		TolerateUnreadable bool
	}

	// CopyResult summarizes a completed directory copy.
	CopyResult struct {
		// Skipped lists the source-relative paths that were not copied, sorted.
		// It always includes sockets, FIFOs, and device nodes, which have no
		// copyable content, and additionally includes unreadable entries when
		// CopyOptions.TolerateUnreadable is set.
		Skipped []string
		// Copied counts the regular files written to the destination.
		Copied int
	}

	// MirrorOptions configures a directory mirror.
	MirrorOptions struct {
		// Preserve lists destination-relative paths that must survive the mirror
		// even though the source omits them, along with any parent directory that
		// still contains one. It is how a restore keeps files the backup could not
		// read.
		Preserve []string
	}
)
