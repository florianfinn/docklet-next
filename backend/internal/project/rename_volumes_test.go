// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for typed volume refusals of a stack rename.

package project

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/types/backup"
)

func TestRenameRefusalKeepsItsCodeOnTheWire(t *testing.T) {
	for _, code := range []string{"volume.workspace-busy", "volume.copy-incomplete"} {
		err := fmt.Errorf("failed to rename project volumes: %w", errors.Join(backup.NewProblem(409, code, nil), errors.New("cleanup")))
		var problem *backup.Problem
		require.ErrorAs(t, projectUpdateHTTPErrorInternal(err), &problem)
		require.Equal(t, 409, problem.Status)
		require.Equal(t, code, problem.Code)
	}
	var problem *backup.Problem
	require.False(t, errors.As(projectUpdateHTTPErrorInternal(backup.NewProblem(409, "not-in-the-contract", nil)), &problem))
}
