// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original check of the environment of an engine container.

package rustic

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

// Without warnings in the output of a backup nobody learns which files it could not read.
func TestRunAsksABackupForWarnings(t *testing.T) {
	for command, level := range map[string]string{"backup": "warn", "restore": "error"} {
		var env []string
		daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if strings.HasSuffix(r.URL.Path, "/containers/create") {
				var body struct{ Env []string }
				_ = json.NewDecoder(r.Body).Decode(&body)
				env = body.Env
				http.Error(w, `{"message":"stop here"}`, http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte("{}"))
		}))
		cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.49"))
		require.NoError(t, err)
		_, err = Run(t.Context(), cli, "synthetic", []string{command, "--json"}, nil, nil, "")
		require.Error(t, err)
		require.Contains(t, env, "RUSTIC_LOG_LEVEL="+level, command)
		daemon.Close()
	}
}
