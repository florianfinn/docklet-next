// Source: docklet-next/issues/533
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 named reason for a stack runtime action refused at admission by an unreadable stack .env.

package activity

import (
	"errors"
	"os"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
)

// runtimeEnvUnreadable maps a resolve failure caused by the target stack's own
// unreadable .env (the S5 producer) to the existing refusal with that reason named;
// nil for every other failure. The detail never carries a host path.
func runtimeEnvUnreadable(err error) *imageDTO.OperationError {
	if !errors.Is(err, common.ErrProjectEnvUnreadable) {
		return nil
	}
	uid, gid, file := os.Geteuid(), os.Getegid(), ".env"
	if identity, ok := errors.AsType[*common.ProjectEnvUnreadableError](err); ok {
		uid, gid, file = identity.UID, identity.GID, identity.FileName()
	}
	return imageDTO.NewRuntimeEnvUnreadable(uid, gid, file)
}
