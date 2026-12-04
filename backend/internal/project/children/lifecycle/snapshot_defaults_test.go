// Source: docklet-next/backend/internal/project/children/lifecycle/snapshot.go
// Revision: 7dc570cce82758446a1e944ed1a6b692bc1b5379
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original regression test for Compose default-true fields in JSON copies.

package lifecycle

import (
	"encoding/json"
	"testing"

	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/require"
)

func TestSnapshotKeepsComposeDefaultTrueFields(t *testing.T) {
	model := &compose.Project{Name: "example", Services: compose.Services{"app": {
		Name:     "app",
		EnvFiles: []compose.EnvFile{{Path: "/srv/example/required.env", Required: true}, {Path: "/srv/example/optional.env", Required: false}},
		Volumes: []compose.ServiceVolumeConfig{
			{Type: "bind", Source: "/srv/example/data", Target: "/data", Bind: &compose.ServiceVolumeBind{CreateHostPath: true}},
			{Type: "bind", Source: "/srv/example/conf", Target: "/conf", Bind: &compose.ServiceVolumeBind{CreateHostPath: false}},
		},
	}}}
	body, err := json.Marshal(&Snapshot{Model: model})
	require.NoError(t, err)
	var out Snapshot
	require.NoError(t, json.Unmarshal(body, &out))
	app := out.Model.Services["app"]
	require.True(t, bool(app.Volumes[0].Bind.CreateHostPath), "an omitted default reads back as true")
	require.False(t, bool(app.Volumes[1].Bind.CreateHostPath), "an explicit false stays false")
	require.True(t, bool(app.EnvFiles[0].Required))
	require.False(t, bool(app.EnvFiles[1].Required))
	require.Equal(t, Hash(model), Hash(out.Model))
}
