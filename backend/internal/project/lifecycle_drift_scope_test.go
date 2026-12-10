// Source: docklet-next/issues/825
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Lifecycle execution-scope drift regression matrix.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"context"
	compose "github.com/compose-spec/compose-go/v2/types"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

func TestLifecycleDriftScope(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		selection   []string
		code        string
	}{
		{"D10-1 ordinary dependency", "  sibling:\n    image: registry.example.com/side:1\n    depends_on: [app]\n", []string{"sibling"}, ""},
		{"D10-2 selected", "", []string{"app"}, "compose.image-drift"},
		{"D10-3 restart dependent", "  sibling:\n    image: registry.example.com/side:1\n", []string{"sibling"}, "compose.image-drift"},
		{"D10-3 transitive restart dependent", "  sibling:\n    image: registry.example.com/side:1\n  middle:\n    image: registry.example.com/middle:1\n    depends_on:\n      sibling:\n        condition: service_started\n        restart: true\n", []string{"sibling"}, "compose.image-drift"},
		{"D10-4 whole stack", "", nil, "compose.image-drift"},
		{"D10-5 namespace", "  sibling:\n    image: registry.example.com/side:1\n    network_mode: service:app\n", []string{"sibling"}, "update.service-coupled"},
		{"D10-5 volume", "  sibling:\n    image: registry.example.com/side:1\n    volumes_from: [app]\n", []string{"sibling"}, "update.service-coupled"},
		{"D10-6 expanded namespace", "  sibling:\n    image: registry.example.com/side:1\n  outside:\n    image: registry.example.com/outside:1\n", []string{"sibling"}, "update.service-coupled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := driftFixture(t)
			source := driftSource
			switch tc.name {
			case "D10-3 restart dependent":
				source += "    depends_on:\n      sibling:\n        condition: service_started\n        restart: true\n"
			case "D10-6 expanded namespace":
				source += "    network_mode: service:outside\n    depends_on:\n      sibling:\n        condition: service_started\n        restart: true\n"
			case "D10-3 transitive restart dependent":
				source += "    depends_on:\n      middle:\n        condition: service_started\n        restart: true\n"
			}
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source+tc.extra), 0600))
			for i, name := range []string{"sibling", "middle", "outside"} {
				if !strings.Contains(tc.extra, "  "+name+":") {
					continue
				}
				w := f.workloads["app"]
				w.ID = strings.Repeat(string(rune('1'+i)), 64)
				w.Service, w.Reference = name, "registry.example.com/"+name+":1"
				if name == "sibling" {
					w.Reference = "registry.example.com/side:1"
				}
				f.tags[w.Reference] = lifecycleOldID
				f.workloads[name] = w
			}
			p, snap, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
			require.NoError(t, err)
			// Explicit coupling is validated before drift in the public preflight.
			err = lifecycleValidateServiceScope(snap, tc.selection)
			if err == nil {
				err = f.service.requireLifecycleImageDrift(t.Context(), p, snap, tc.selection)
			}
			if tc.code != "" {
				lifecycleCode(t, err, tc.code)
				return
			}
			require.NoError(t, err)
			model, err := lifecycleDeployModel(snap, tc.selection)
			require.NoError(t, err)
			require.NotContains(t, model.Services, "app")
			before := f.workloads["app"]
			// The public admission passes drift and reaches the ordinary baseline gate.
			_, err = f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: snap.SavedRevision, Services: tc.selection})
			lifecycleCode(t, err, "update.baseline-unavailable")
			f.up = func(_ context.Context, deployed *compose.Project) error {
				require.NotContains(t, deployed.Services, "app")
				return nil
			}
			require.NoError(t, f.service.deployLifecycle(t.Context(), snap, false, snap, tc.selection...))
			require.Equal(t, 1, f.deploys)
			require.Equal(t, before, f.workloads["app"])
		})
	}
}

// A restart dependent joins the deployment with its current image: sharing a
// YAML image anchor with an unselected service does not refuse the update.
func TestLifecycleDriftScopeRestartDependentSharedAnchor(t *testing.T) {
	f := newLifecycleFixture(t)
	source := "x-img: &img registry.example.com/shared:1\nservices:\n  sibling:\n    image: registry.example.com/side:1\n  web:\n    image: *img\n    depends_on:\n      sibling:\n        condition: service_started\n        restart: true\n  worker:\n    image: *img\n"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
	delete(f.workloads, "app")
	for i, name := range []string{"sibling", "web", "worker"} {
		ref := "registry.example.com/shared:1"
		if name == "sibling" {
			ref = "registry.example.com/side:1"
		}
		f.tags[ref] = lifecycleOldID
		f.workloads[name] = lifecycleWorkload{ID: strings.Repeat(string(rune('1'+i)), 64), Service: name, Project: "example-stack", Reference: ref, ImageID: lifecycleOldID, Running: true}
	}
	p, snap, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	require.NoError(t, lifecycleValidateServiceScope(snap, []string{"sibling"}))
	require.NoError(t, f.service.requireLifecycleImageDrift(t.Context(), p, snap, []string{"sibling"}))
}
