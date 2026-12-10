// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original proof that a failed image observation keeps newer own results (K-6, #724).

package imageupdate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

// The failed image read runs the whole failure chain: the no-identity
// invalidation, the digest-consumer invalidation and each consumer's save.
func TestFailedImageObservationKeepsNewerOwnResults(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	ref := "registry.example.com/app:1.0.0"
	id := "sha256:" + strings.Repeat("a", 64)
	next := "sha256:" + strings.Repeat("b", 64)
	labels := map[string]string{"com.getarcaneapp.arcane.updater.strategy": "digest"}
	native, err := identity.DecodeObservation("native-v1:classic:linux/amd64", id, next)
	require.NoError(t, err)
	own := func(cid string, at time.Time) ImageUpdateRecord {
		r := ImageUpdateRecord{ID: "container::" + cid, ContainerID: cid, ImageID: id, Repository: "registry.example.com/app", Tag: "1.0.0", PolicyKey: imageref.UpdatePolicyKey(ref, labels), HasUpdate: true, CheckTime: at}
		r.SetNativeObservation(native)
		return r
	}
	start := time.Now().UTC()
	// A newer own result stored under another policy key (labels changed since) must
	// survive policy cleanup too; so must a newer stack row of the same repository and tag.
	repolicy := own("repolicy", start.Add(time.Hour))
	repolicy.PolicyKey = imageref.UpdatePolicyKey(ref, map[string]string{"com.getarcaneapp.arcane.updater.strategy": "tag"})
	stack := own("unused", start.Add(time.Hour))
	stack.ID, stack.ContainerID, stack.ProjectID, stack.ServiceName = "project::stack::app", "", "stack", "app"
	require.NoError(t, db.Create(&[]ImageUpdateRecord{own("newer", start.Add(time.Hour)), own("older", start.Add(-time.Hour)), repolicy, stack}).Error)
	consumers := []container.Summary{{ID: "newer", Image: ref, ImageID: id, Labels: labels}, {ID: "older", Image: ref, ImageID: id, Labels: labels}, {ID: "repolicy", Image: ref, ImageID: id, Labels: labels}}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_ = json.NewEncoder(w).Encode(consumers)
		case strings.Contains(r.URL.Path, "/containers/"):
			cid := strings.Split(strings.Split(r.URL.Path, "/containers/")[1], "/")[0]
			_ = json.NewEncoder(w).Encode(container.InspectResponse{ID: cid, Image: id, Config: &container.Config{Image: ref, Labels: labels}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(daemon.Close)
	svc := NewImageUpdateService(db, nil, nil, &docker.DockerClientService{Client: newImageUpdateTestDockerClientInternal(t, daemon)}, nil, nil, nil)
	result, err := svc.ReadUpdateInfo(t.Context(), ref)
	require.NoError(t, err)
	require.Contains(t, []string{"unknown", "error"}, result.State)

	stored := func(cid string) ImageUpdateRecord {
		var r ImageUpdateRecord
		require.NoError(t, db.First(&r, "id = ?", "container::"+cid).Error)
		return r
	}
	newer := stored("newer")
	require.True(t, newer.HasUpdate, "a newer own result survives the failed image observation")
	require.NotNil(t, newer.Platform)
	require.Nil(t, newer.LastError)
	for _, kept := range []string{"container::repolicy", "project::stack::app"} {
		var r ImageUpdateRecord
		require.NoError(t, db.First(&r, "id = ?", kept).Error, kept)
		require.True(t, r.HasUpdate, kept)
		require.NotNil(t, r.Platform, kept)
	}
	older := stored("older")
	require.False(t, older.HasUpdate, "an older own result is invalidated as before")
	require.Nil(t, older.Platform)
}
