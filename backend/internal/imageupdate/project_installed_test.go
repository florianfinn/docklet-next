// Source: docklet-next/docs/design/images-updates-identity.md
// Revision: 8a0cee3e7059c6fa3fd5981ace68a7380a5e107b
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original proof that installed stack services acknowledge only their own checks by store-native key.

package imageupdate

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMarkProjectServicesInstalledMatchesStoreNativeKey(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	old := "sha256:" + strings.Repeat("a", 64)
	next := "sha256:" + strings.Repeat("b", 64)
	index := "sha256:" + strings.Repeat("c", 64)
	row := func(project, service, store string) ImageUpdateRecord {
		return ImageUpdateRecord{ID: "project::" + project + "::" + service, ProjectID: project, ServiceName: service, Repository: "registry.example.com/app", Tag: "stable", CheckTime: time.Now().UTC(), Platform: new("native-v1:" + store + ":linux/amd64"), CurrentDigest: &old, LatestDigest: &next, HasUpdate: true, UpdateType: UpdateTypeDigest}
	}
	legacy := row("stack", "legacy", "classic")
	legacy.Platform = new("linux/amd64")
	rows := []ImageUpdateRecord{row("stack", "classic", "classic"), row("stack", "containerd", "containerd"), row("stack", "manifest-only", "classic"), legacy, row("stack", "unselected", "classic"), row("other", "classic", "classic")}
	require.NoError(t, db.Create(&rows).Error)
	svc := &ImageUpdateService{db: db}
	installed := map[string]InstalledImage{
		"classic":    {ImageID: next},
		"containerd": {ImageID: index, Digest: next},
		// A classic check stores the image ID; an equal manifest digest is not that key.
		"manifest-only": {ImageID: index, Digest: next},
		"legacy":        {ImageID: next},
	}
	require.NoError(t, svc.MarkProjectServicesInstalled(t.Context(), "stack", installed, installed))
	pending := map[string]bool{}
	var got []ImageUpdateRecord
	require.NoError(t, db.Find(&got).Error)
	for _, r := range got {
		pending[r.ID] = r.HasUpdate
		if !r.HasUpdate {
			require.Equal(t, next, *r.CurrentDigest)
		}
	}
	require.Equal(t, map[string]bool{"project::stack::classic": false, "project::stack::containerd": false, "project::stack::manifest-only": true, "project::stack::legacy": true, "project::stack::unselected": true, "project::other::classic": true}, pending)
}
