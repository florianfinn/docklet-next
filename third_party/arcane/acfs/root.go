// Source: getarcaneapp/kit/acfs/root.go
// Revision: 5abe520b6ee943c939de1bcc09b560138c2973b6
// Retrieved: 2026-11-29
// License: BSD-3-Clause
// Deviations: None

package acfs

type (
	// Root confines every operation to Path. Its methods take absolute logical paths
	// such as "/a/b"; the zero Root fails every operation.
	Root struct {
		// Path is the host directory that logical paths are resolved against.
		Path string
	}
)
