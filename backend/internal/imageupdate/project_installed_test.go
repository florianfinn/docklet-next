// Source: docklet-next/docs/design/images-updates-identity.md
// Revision: 8a0cee3e7059c6fa3fd5981ace68a7380a5e107b
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original proof that installed stack services acknowledge only their own checks.

package imageupdate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

func TestMarkProjectServicesInstalledScopesAndSkipsUnresolvable(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	old := "sha256:" + strings.Repeat("a", 64)
	next := "sha256:" + strings.Repeat("b", 64)
	row := func(project, service, repository string) ImageUpdateRecord {
		return ImageUpdateRecord{ID: "project::" + project + "::" + service, ProjectID: project, ServiceName: service, Repository: repository, Tag: "stable", CheckTime: time.Now().UTC(), Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: &old, LatestDigest: &next, HasUpdate: true, UpdateType: UpdateTypeDigest}
	}
	// An unresolvable selected row must not abort the acknowledgement of the others.
	rows := []ImageUpdateRecord{row("stack", "app", "registry.example.com/app"), row("stack", "aaa-missing", "registry.example.com/missing"), row("other", "app", "registry.example.com/app"), row("stack", "unselected", "registry.example.com/app")}
	require.NoError(t, db.Create(&rows).Error)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "missing") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Id": next, "Os": "linux", "Architecture": "amd64"})
	}))
	t.Cleanup(daemon.Close)
	c, err := client.New(client.WithHost(daemon.URL), client.WithHTTPClient(daemon.Client()), client.WithAPIVersion("1.49"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	svc := &ImageUpdateService{db: db, dockerService: &docker.DockerClientService{Client: c}}
	require.NoError(t, svc.MarkProjectServicesInstalled(t.Context(), "stack", map[string]string{"app": "registry.example.com/app:stable", "aaa-missing": "registry.example.com/missing:stable"}))
	pending := map[string]bool{}
	var got []ImageUpdateRecord
	require.NoError(t, db.Find(&got).Error)
	for _, r := range got {
		pending[r.ID] = r.HasUpdate
	}
	require.Equal(t, map[string]bool{"project::stack::app": false, "project::stack::aaa-missing": true, "project::other::app": true, "project::stack::unselected": true}, pending)
}
