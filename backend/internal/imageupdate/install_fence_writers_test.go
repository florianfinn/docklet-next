// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original proof that the other writers of stack update rows keep an acknowledged row (#824).

package imageupdate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

// acknowledgedStackRow stores a stack check A→B and acknowledges the verified
// install of B through the production acknowledgement.
func acknowledgedStackRow(t *testing.T, db *database.DB, svc *ImageUpdateService, store string) ImageUpdateRecord {
	t.Helper()
	row := fenceRow("app", store, fenceA, fenceB)
	row.CheckTime = time.Now().UTC().Add(-time.Minute)
	require.NoError(t, db.Create(&row).Error)
	installed := map[string]InstalledImage{"app": {ImageID: fenceB, Digest: fenceB}}
	require.NoError(t, svc.MarkProjectServicesInstalled(t.Context(), "stack", installed, installed))
	got := fenceStored(t, db, "app")
	require.False(t, got.HasUpdate)
	require.Equal(t, fenceB, *got.CurrentDigest)
	return got
}

// pulledDaemon answers image inspects with pulled as the local image; inspect
// runs once before the hook.
func pulledDaemon(t *testing.T, store, pulled string, hook func()) *docker.DockerClientService {
	t.Helper()
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if hook != nil {
			hook()
			hook = nil
		}
		row := map[string]any{"Id": pulled, "Os": "linux", "Architecture": "amd64"}
		if store == "containerd" {
			row["Descriptor"] = map[string]any{"digest": pulled, "mediaType": "application/vnd.oci.image.manifest.v1+json"}
		}
		_ = json.NewEncoder(w).Encode(row)
	}))
	t.Cleanup(daemon.Close)
	// The platform descriptor of a containerd image needs API 1.49.
	c, err := client.New(client.WithHost(daemon.URL), client.WithHTTPClient(daemon.Client()), client.WithAPIVersion("1.49"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return &docker.DockerClientService{Client: c}
}

// A pull reaching an acknowledged stack row through the public entry leaves it
// acknowledged: a pull of the installed image keeps it current, a pull of a
// moved tag (C) is not its candidate, and a legacy row of the same reference
// does not route the native row to the legacy fallback (row 19).
func TestPullAcknowledgementKeepsAcknowledgedStackRow(t *testing.T) {
	for _, store := range []string{"classic", "containerd"} {
		for _, scenario := range []string{"installed", "moved-tag", "mixed-legacy"} {
			t.Run(store+"/"+scenario, func(t *testing.T) {
				db := setupImageUpdateRegistryTestDBInternal(t)
				pulled := fenceB
				if scenario != "installed" {
					pulled = fenceC
				}
				svc := &ImageUpdateService{db: db, dockerService: pulledDaemon(t, store, pulled, nil)}
				acknowledgedStackRow(t, db, svc, store)
				if scenario == "mixed-legacy" {
					legacy := ImageUpdateRecord{ID: "project::legacy::app", ProjectID: "legacy", ServiceName: "app", Repository: "registry.example.com/app", Tag: "stable", CheckTime: time.Now().UTC(), CurrentDigest: new(fenceA), LatestDigest: new(fenceC), HasUpdate: true, UpdateType: UpdateTypeDigest}
					require.NoError(t, db.Create(&legacy).Error)
				}
				require.NoError(t, svc.MarkImageRefUpToDateAfterPull(t.Context(), "registry.example.com/app:stable"))
				got := fenceStored(t, db, "app")
				require.False(t, got.HasUpdate)
				require.Equal(t, fenceB, *got.CurrentDigest, "the acknowledged row keeps the installed image")
				require.Equal(t, fenceB, *got.LatestDigest)
				require.NotNil(t, got.Platform)
			})
		}
	}
}

// A pull acknowledgement whose row changed while Docker was read (here only its
// check time) leaves the newer row untouched (row 20). Candidate and container
// mismatches are pinned in TestIdentityPullAcknowledgementStores.
func TestPullAcknowledgementKeepsRowChangedDuringRead(t *testing.T) {
	for _, store := range []string{"classic", "containerd"} {
		t.Run(store, func(t *testing.T) {
			db := setupImageUpdateRegistryTestDBInternal(t)
			row := fenceRow("app", store, fenceA, fenceB)
			row.CheckTime = time.Now().UTC().Add(-time.Hour)
			require.NoError(t, db.Create(&row).Error)
			newer := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
			svc := &ImageUpdateService{db: db, dockerService: pulledDaemon(t, store, fenceB, func() {
				require.NoError(t, db.Model(&ImageUpdateRecord{}).Where("id = ?", row.ID).Update("check_time", newer).Error)
			})}
			require.NoError(t, svc.MarkImageRefUpToDateAfterPull(t.Context(), "registry.example.com/app:stable"))
			got := fenceStored(t, db, "app")
			require.True(t, newer.Equal(got.CheckTime), "the row replaced during the read stays as written")
			require.True(t, got.HasUpdate)
		})
	}
}

// failingImageRead is a daemon without a local image for the reference; hook
// runs at the first request, inside the observation.
func failingImageRead(t *testing.T, hook func()) *docker.DockerClientService {
	t.Helper()
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// The observation's start time is taken after the client handshake.
		if hook != nil && strings.Contains(r.URL.Path, "/images/") {
			hook()
			hook = nil
		}
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			_ = json.NewEncoder(w).Encode([]container.Summary{})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(daemon.Close)
	return &docker.DockerClientService{Client: newImageUpdateTestDockerClientInternal(t, daemon)}
}

// The no-local-identity failure (K-6) against an acknowledged stack row: an
// observation that started before the acknowledgement keeps it; one that starts
// after it clears the candidate and never reports an update (row 21).
func TestFailedImageObservationAgainstAcknowledgedStackRow(t *testing.T) {
	for _, order := range []string{"started-before", "started-after"} {
		t.Run(order, func(t *testing.T) {
			db := setupImageUpdateRegistryTestDBInternal(t)
			var svc *ImageUpdateService
			acknowledge := func() { acknowledgedStackRow(t, db, svc, "classic") }
			var hook func()
			if order == "started-before" {
				hook = acknowledge
			}
			svc = NewImageUpdateService(db, nil, nil, failingImageRead(t, hook), nil, nil, nil)
			if order == "started-after" {
				acknowledge()
				time.Sleep(10 * time.Millisecond)
			}
			result, err := svc.ReadUpdateInfo(t.Context(), "registry.example.com/app:stable")
			require.NoError(t, err)
			require.Contains(t, []string{"unknown", "error"}, result.State)
			got := fenceStored(t, db, "app")
			require.False(t, got.HasUpdate)
			if order == "started-before" {
				require.NotNil(t, got.Platform, "an older failure keeps the acknowledgement")
				require.Equal(t, fenceB, *got.CurrentDigest)
			} else {
				require.Nil(t, got.Platform, "a newer failure clears the candidate")
				require.Nil(t, got.LatestDigest)
			}
		})
	}
}
