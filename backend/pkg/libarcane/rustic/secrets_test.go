// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original proof that a replacement password leaves the command line.

package rustic

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReplacementPasswordMovesToAFile(t *testing.T) {
	original := []string{"key", "password", "--new-password", "<example-new>"}
	command, files := secretFiles("<example-old>", original)
	require.Equal(t, []string{"key", "password", "--new-password-file", "/docklet-engine-keys/new-password"}, command)
	require.Equal(t, map[string]string{"password": "<example-old>", "new-password": "<example-new>"}, files)
	require.NotContains(t, strings.Join(command, " "), "example")
	require.Equal(t, "<example-new>", original[3], "the caller's command stays unchanged")
}
