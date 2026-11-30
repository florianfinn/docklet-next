// Source: docklet-next/docs/design/acfs-readoption.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original regression test: a failed helper walk is never trusted (#713).

package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/pkg/utils"
	"github.com/florianfinn/docklet-next/types/volume"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/acfs"
	"go.getarcane.app/acfs/types"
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
// fields that v0.10.4 adds. Records come from the adopted producer; the old shape is the
// same record without those fields, and both decode to the same tree and revision.
func TestVolumeWorkspaceWalkDecodesOldAndNewHelperRecords(t *testing.T) {
	vol := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(vol, "app.conf"), []byte("contents"), 0o640))
	var current, old strings.Builder
	count := 0
	_, walkErr := (acfs.Root{Path: vol}).Walk(t.Context(), "/", types.WalkOptions{}, func(entry types.Entry) error {
		count++
		record, err := json.Marshal(types.WalkRecord{Version: types.ProtocolVersion, Entry: &entry})
		if err != nil {
			return err
		}
		current.Write(append(record, '\n'))
		var fields struct {
			Entry map[string]any `json:"entry"`
		}
		decoder := json.NewDecoder(bytes.NewReader(record))
		decoder.UseNumber() // keep nanosecond timestamps exact
		if err := decoder.Decode(&fields); err != nil {
			return err
		}
		for _, key := range []string{"device", "inode", "uid", "gid"} {
			require.Contains(t, fields.Entry, key, "v0.10.4 producer emits %s", key)
			delete(fields.Entry, key)
		}
		legacy, err := json.Marshal(map[string]any{"entry": fields.Entry, "version": types.ProtocolVersion})
		if err != nil {
			return err
		}
		old.Write(append(legacy, '\n'))
		return nil
	})
	require.NoError(t, walkErr)
	trailer := `{"end":true,"count":` + strconv.Itoa(count) + `,"version":2}` + "\n"
	oldTree, err := decodeVolumeWorkspaceWalkInternal(strings.NewReader(old.String()+trailer), 100, 1<<20)
	require.NoError(t, err)
	currentTree, err := decodeVolumeWorkspaceWalkInternal(strings.NewReader(current.String()+trailer), 100, 1<<20)
	require.NoError(t, err)
	require.Equal(t, oldTree.FileTreeRevision, currentTree.FileTreeRevision)
	require.Equal(t, oldTree.Files, currentTree.Files)
	require.Len(t, currentTree.Files, 1)
}
