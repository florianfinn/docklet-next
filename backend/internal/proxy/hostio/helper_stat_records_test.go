// Source: docklet-next/docs/design/acfs-readoption.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original guard: helper stat records with and without the v0.10.4 fields (#713).

package hostio

import (
	"bufio"
	"context"
	"encoding/binary"
	stdjson "encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/acfs"
	"go.getarcane.app/acfs/types"
)

// statHelperDocker answers Docker exec calls: `acfs stat` gets a record from the adopted
// producer (optionally reduced to the v0.6.2 shape), every other command exits 0.
type statHelperDocker struct {
	t      *testing.T
	root   string
	legacy bool
	mu     sync.Mutex
	execs  map[string][]string
}

func (d *statHelperDocker) output(cmd []string) string {
	if len(cmd) < 6 || cmd[0] != "acfs" || cmd[1] != "stat" {
		return ""
	}
	entry, err := acfs.Root{Path: d.root}.Stat(context.Background(), cmd[5], types.StatOptions{})
	require.NoError(d.t, err)
	record, err := stdjson.Marshal(types.StatResponse{Version: types.ProtocolVersion, Entry: entry})
	require.NoError(d.t, err)
	if !d.legacy {
		return string(record)
	}
	var fields struct {
		Entry map[string]any `json:"entry"`
	}
	decoder := stdjson.NewDecoder(strings.NewReader(string(record)))
	decoder.UseNumber()
	require.NoError(d.t, decoder.Decode(&fields))
	for _, key := range []string{"device", "inode", "uid", "gid"} {
		require.Contains(d.t, fields.Entry, key)
		delete(fields.Entry, key)
	}
	legacy, err := stdjson.Marshal(map[string]any{"entry": fields.Entry, "version": types.ProtocolVersion})
	require.NoError(d.t, err)
	return string(legacy)
}

func (d *statHelperDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case strings.HasSuffix(r.URL.Path, "/containers/helper/exec"):
		var body struct{ Cmd []string }
		require.NoError(d.t, stdjson.NewDecoder(r.Body).Decode(&body))
		id := "exec" + strconv.Itoa(len(d.execs))
		d.execs[id] = body.Cmd
		_, _ = w.Write([]byte(`{"Id":"` + id + `"}`))
	case strings.HasSuffix(r.URL.Path, "/start"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path[strings.Index(r.URL.Path, "/exec/"):], "/exec/"), "/start")
		stdout := d.output(d.execs[id])
		connection, buffer, err := w.(http.Hijacker).Hijack()
		require.NoError(d.t, err)
		defer func() { _ = connection.Close() }()
		writeRawStream(d.t, buffer, stdout)
	case strings.HasSuffix(r.URL.Path, "/json"):
		_, _ = w.Write([]byte(`{"Running":false,"ExitCode":0}`))
	default:
		d.t.Errorf("unexpected Docker request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(500)
	}
}

func writeRawStream(t *testing.T, buffer *bufio.ReadWriter, stdout string) {
	_, _ = buffer.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
	if stdout != "" {
		header := make([]byte, 8)
		header[0] = 1
		binary.BigEndian.PutUint32(header[4:], uint32(len(stdout)))
		_, _ = buffer.Write(header)
		_, _ = buffer.WriteString(stdout)
	}
	require.NoError(t, buffer.Flush())
}

// helperCheck accepts parent directories from the published 0.2.0 helper (v0.6.2 records)
// and from the rebuilt helper (records with device, inode, uid and gid) alike, and still
// refuses a symlinked parent in both shapes.
func TestHelperCheckDecodesOldAndNewStatRecords(t *testing.T) {
	for _, legacy := range []bool{true, false} {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "conf", "site"), 0o755))
		require.NoError(t, os.Symlink("conf", filepath.Join(root, "linked")))
		d := &statHelperDocker{t: t, root: root, legacy: legacy, execs: map[string][]string{}}
		server := httptest.NewServer(d)
		cli, err := client.New(
			client.WithHost(server.URL),
			client.WithAPIVersion("1.41"),
			client.WithHTTPClient(server.Client()),
			client.WithDialContext(func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
			}),
		)
		require.NoError(t, err)

		require.NoError(t, helperCheck(t.Context(), cli, "helper", "conf/site/app.conf"), "legacy=%v", legacy)
		require.Error(t, helperCheck(t.Context(), cli, "helper", "linked/app.conf"), "legacy=%v symlinked parent", legacy)
		stats := 0
		for _, cmd := range d.execs {
			if cmd[0] == "acfs" {
				stats++
			}
		}
		require.Equal(t, 3, stats, "one stat per existing parent segment")
		_ = cli.Close()
		server.Close()
	}
}
