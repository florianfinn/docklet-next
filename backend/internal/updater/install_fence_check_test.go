// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original proof that a stack check takes its install fence before observing and answers with the stored rows (#803).

package updater

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	"github.com/stretchr/testify/require"
)

// A verified install stamped while the check reads Docker makes the save keep
// the stored row of that service, and the check answers with that row.
func TestCheckProjectUpdatesFencesInstallDuringObservation(t *testing.T) {
	ctx := t.Context()
	node := newPolicyFixture(t)
	services := newObservationServices(t, node)
	id := "project::" + acceptanceProjectID + "::app"
	current, latest := "sha256:"+strings.Repeat("1", 64), "sha256:"+strings.Repeat("2", 64)
	stored := imageupdate.ImageUpdateRecord{ID: id, ProjectID: acceptanceProjectID, ServiceName: "app", PolicyKey: imageref.UpdatePolicyKey(acceptanceDeployRef, nil), Repository: "registry.example.com/app", Tag: "stored", CheckTime: time.Now().UTC(), Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: &current, LatestDigest: &latest, HasUpdate: true, UpdateType: imageupdate.UpdateTypeDigest}
	require.NoError(t, node.db.Create(&stored).Error)
	var once sync.Once
	services.onDockerRequest = func() {
		once.Do(func() {
			require.NoError(t, services.checks.MarkProjectServicesInstalled(ctx, acceptanceProjectID, map[string]imageupdate.InstalledImage{"app": {ImageID: current}}, nil))
		})
	}
	checked, err := node.s.CheckProjectUpdates(ctx, acceptanceProjectID)
	require.NoError(t, err)
	var row imageupdate.ImageUpdateRecord
	require.NoError(t, node.db.First(&row, "id = ?", id).Error)
	require.Equal(t, "stored", row.Tag, "the check observed before the stamp and did not see the stamped image")
	require.Contains(t, checked.ServiceUpdates, "app")
	require.NotNil(t, checked.ServiceUpdates["app"].UpdateInfo)
	require.True(t, checked.ServiceUpdates["app"].UpdateInfo.HasUpdate, "the answer is the stored row, not the fenced observation")
}
