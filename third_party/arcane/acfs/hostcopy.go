// Source: getarcaneapp/kit/acfs/hostcopy.go
// Revision: 5abe520b6ee943c939de1bcc09b560138c2973b6
// Retrieved: 2026-11-29
// License: BSD-3-Clause
// Deviations: Local module identity go.getarcane.app/acfs and adopted Kit import paths.

package acfs

import (
	"context"

	acfstypes "go.getarcane.app/acfs/types"
)

// CopyDir copies the host directory sourceDir into destinationDir like Root.CopyTo.
func (Host) CopyDir(ctx context.Context, sourceDir, destinationDir string, options acfstypes.CopyOptions) (acfstypes.CopyResult, error) {
	source, err := cleanHostPath(sourceDir)
	if err != nil {
		return acfstypes.CopyResult{}, err
	}
	destination, err := cleanHostPath(destinationDir)
	if err != nil {
		return acfstypes.CopyResult{}, err
	}
	return Root{Path: source}.CopyTo(ctx, Root{Path: destination}, options)
}

// MirrorDir makes the host directory destinationDir match sourceDir like Root.MirrorTo.
func (Host) MirrorDir(ctx context.Context, sourceDir, destinationDir string, options acfstypes.MirrorOptions) error {
	source, err := cleanHostPath(sourceDir)
	if err != nil {
		return err
	}
	destination, err := cleanHostPath(destinationDir)
	if err != nil {
		return err
	}
	return Root{Path: source}.MirrorTo(ctx, Root{Path: destination}, options)
}
