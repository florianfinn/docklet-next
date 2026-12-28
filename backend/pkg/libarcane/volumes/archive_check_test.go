// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for the completeness check of a volume copy.

package volumes

import (
	"archive/tar"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dto "github.com/florianfinn/docklet-next/types/backup"
)

func copyStream(t *testing.T, names ...string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := tar.NewWriter(&buffer)
	require.NoError(t, archive.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755}))
	for _, name := range names {
		require.NoError(t, archive.WriteHeader(&tar.Header{Name: name, Size: 700, Mode: 0o600}))
		_, err := archive.Write(make([]byte, 700))
		require.NoError(t, err)
	}
	require.NoError(t, archive.Close())
	return buffer.Bytes()
}

// attachOutput answers an attach request with the whole output of a helper.
func attachOutput(t *testing.T, w http.ResponseWriter, text string) {
	t.Helper()
	connection, _, err := http.NewResponseController(w).Hijack()
	if !assert.NoError(t, err) {
		return
	}
	defer func() { _ = connection.Close() }()
	header := make([]byte, 8)
	header[0] = 1
	binary.BigEndian.PutUint32(header[4:], uint32(len(text)))
	_, _ = io.WriteString(connection, "HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
	_, _ = connection.Write(append(header, text...))
}

func TestVolumeCopyMustContainEverySourceFile(t *testing.T) {
	complete := copyStream(t, "./app.db", "./line\nbreak")
	for _, tc := range []struct {
		name            string
		stream          []byte
		listing, kinds  string
		code, wantError string
		sockets         int
	}{
		{name: "complete", stream: complete, listing: ".\n./app.db\n./line\nbreak\n"},
		{name: "skipped file", stream: complete, listing: ".\n./app.db\n./secret.key\n", kinds: "regular file\n", code: "volume.copy-incomplete"},
		{name: "socket", stream: complete, listing: ".\n./app.db\n./app.sock\n", kinds: "socket\n"},
		{name: "socket and skipped file", stream: complete, listing: ".\n./app.sock\n./secret.key\n", kinds: "socket\nregular file\n", code: "volume.copy-incomplete"},
		{name: "vanished meanwhile", stream: complete, listing: ".\n./app.sock\n./gone\n", kinds: "socket\n", code: "volume.copy-incomplete"},
		{name: "missing file after many sockets", stream: complete, listing: ".\n" + strings.Repeat("./app.sock\n", 100) + "./secret.key\n", sockets: 100, kinds: "regular file\n", code: "volume.copy-incomplete"},
		{name: "name that is not valid UTF-8", stream: copyStream(t, "./B\xfccher.pdf"), listing: ".\n./B\xfccher.pdf\n"},
		{name: "listing without its beginning", stream: complete, listing: "./app.db\n", wantError: "no beginning"},
		{name: "cut inside a file", stream: complete[:1200], listing: ".\n./app.db\n", wantError: ErrIncompleteArchive.Error()},
		{name: "cut between files", stream: complete[:512+512+1024], listing: ".\n./app.db\n", wantError: ErrIncompleteArchive.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var received []byte
			commands := map[string]string{}
			created, removed, checks := 0, 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				path := r.URL.Path
				switch {
				case strings.HasSuffix(path, "/containers/create"):
					var request struct {
						Cmd        []string
						HostConfig container.HostConfig
					}
					assert.NoError(t, json.NewDecoder(r.Body).Decode(&request))
					created++
					id := string(rune('a' + created))
					commands[id] = request.Cmd[0]
					if request.Cmd[0] != "sleep" {
						assert.Equal(t, []string{"source:" + projectVolumeCopyMountPathInternal + ":ro"}, request.HostConfig.Binds, "a check only reads the source")
					}
					_ = json.NewEncoder(w).Encode(map[string]string{"Id": id})
				case strings.HasSuffix(path, "/archive") && r.Method == http.MethodGet:
					stat, _ := json.Marshal(container.PathStat{Name: "volume"})
					w.Header().Set("X-Docker-Container-Path-Stat", base64.StdEncoding.EncodeToString(stat))
					_, _ = w.Write(tc.stream)
				case strings.HasSuffix(path, "/archive"):
					received, _ = io.ReadAll(r.Body)
				case strings.HasSuffix(path, "/start"):
					w.WriteHeader(204)
				case strings.HasSuffix(path, "/wait"):
					code := 0
					if tc.name == "vanished meanwhile" && commands[strings.Split(path, "/")[3]] == "stat" {
						code = 1
					}
					_ = json.NewEncoder(w).Encode(map[string]int{"StatusCode": code})
				case strings.HasSuffix(path, "/attach"):
					text := tc.listing
					if commands[strings.Split(path, "/")[3]] == "stat" {
						checks++
						text = tc.kinds
						if tc.sockets > 0 && checks == 1 {
							text = strings.Repeat("socket\n", tc.sockets)
						}
					}
					attachOutput(t, w, text)
				case r.Method == http.MethodDelete:
					removed++
					w.WriteHeader(204)
				default:
					t.Errorf("unexpected Docker request: %s %s", r.Method, path)
				}
			}))
			t.Cleanup(server.Close)
			err := copyProjectVolumeDataInternal(t.Context(), newTestDockerClientInternal(t, server), projectVolumeCopyRuntimeInternal{Image: "tools"}, "source", "target")
			require.Equal(t, created, removed, "every helper is removed")
			switch {
			case tc.code != "":
				var problem *dto.Problem
				require.ErrorAs(t, err, &problem)
				require.Equal(t, tc.code, problem.Code)
				require.NotContains(t, err.Error(), "secret.key")
			case tc.wantError != "":
				require.ErrorContains(t, err, tc.wantError)
			default:
				require.NoError(t, err)
				require.Equal(t, tc.stream, received)
			}
		})
	}
}
