// Source: docklet-next/docs/design/acfs-readoption.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original regression test: a failed helper walk is never trusted (#713).

package workspace

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/pkg/utils"
	"github.com/florianfinn/docklet-next/types/volume"
	"github.com/stretchr/testify/require"
)

// The helper streams a complete, valid walk with its trailer and then exits non-zero:
// the exit status wins over the parsed records.
func TestVolumeWorkspaceWalkExitFailureWinsOverCompleteStream(t *testing.T) {
	for _, exit := range []int{0, 1} {
		h := &bindFileHelper{t: t, vol: t.TempDir(), stage: t.TempDir(), walkExit: exit}
		require.NoError(t, os.WriteFile(filepath.Join(h.vol, "app.conf"), []byte("contents"), 0o640))
		server := httptest.NewServer(h.docker("/srv/example/app.conf"))
		t.Cleanup(server.Close)
		svc := NewService(Dependencies{
			Docker:        docker.NewDockerClientService(t.Context(), nil, nil, nil).WithClient(newVolumeWorkspaceTestDockerClientInternal(t, server)),
			Locks:         &utils.KeyedMutex{},
			BindKind:      func(string) string { return "file" },
			AcquireHelper: func(context.Context, string) (string, func(), error) { return "helper", func() {}, nil },
			RequireACFS:   func(context.Context, string, string) error { return nil },
			Exec:          h.exec,
		})
		tree, err := svc.GetVolumeWorkspace(t.Context(), volume.BindKey("/srv/example/app.conf"))
		if exit == 0 {
			require.NoError(t, err)
			require.NotNil(t, tree)
			continue
		}
		require.Error(t, err, "walk exit %d", exit)
		require.Nil(t, tree)
	}
}

// Walk records from the published 0.2.0 helper (acfs v0.6.2) lack the identity and owner
// fields that v0.10.4 adds; both shapes decode to the same tree and revision.
func TestVolumeWorkspaceWalkDecodesOldAndNewHelperRecords(t *testing.T) {
	const old = `{"entry":{"modTime":"2026-11-29T00:00:00Z","modTimeUnixNano":1795996800000000000,"name":"app.conf","path":"/app.conf","mode":"-rw-r-----","size":8,"unixMode":416,"isDirectory":false,"isSymlink":false},"version":2}
{"end":true,"count":1,"version":2}
`
	const current = `{"entry":{"modTime":"2026-11-29T00:00:00Z","modTimeUnixNano":1795996800000000000,"name":"app.conf","path":"/app.conf","mode":"-rw-r-----","size":8,"device":2049,"inode":1234,"uid":1000,"gid":1000,"unixMode":416,"isDirectory":false,"isSymlink":false},"version":2}
{"end":true,"count":1,"version":2}
`
	oldTree, err := decodeVolumeWorkspaceWalkInternal(strings.NewReader(old), 100, 1<<20)
	require.NoError(t, err)
	currentTree, err := decodeVolumeWorkspaceWalkInternal(strings.NewReader(current), 100, 1<<20)
	require.NoError(t, err)
	require.Equal(t, oldTree.FileTreeRevision, currentTree.FileTreeRevision)
	require.Equal(t, oldTree.Files, currentTree.Files)
}
