// Source: getarcaneapp/kit/acfs/entry_other.go
// Revision: 5abe520b6ee943c939de1bcc09b560138c2973b6
// Retrieved: 2026-11-29
// License: BSD-3-Clause
// Deviations: None

//go:build !unix

package acfs

import "os"

// fileIdentity reports zeros where the platform has no Stat_t.
func fileIdentity(os.FileInfo) (uid, gid int, device, inode uint64) {
	return 0, 0, 0, 0
}
