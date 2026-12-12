// Source: docklet-next/docs/design/image-versions-and-variable-updates.md
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 proofs for deploy-time environment consumers and inactive-profile capture (S5 review R1, R2).

package project

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

func requireEnvRefusal(t *testing.T, err error, reason string) {
	t.Helper()
	var problem *imageDTO.OperationError
	require.True(t, errors.As(err, &problem), "err=%v", err)
	require.Equal(t, "update.image-binding-unsupported", problem.Problem.Code)
	require.NotNil(t, problem.Problem.Binding)
	require.Equal(t, reason, problem.Problem.Binding.Reason)
}

// S5-R1: Compose reads secrets and configs with an environment source from the
// project environment at deploy time; a rewrite that changes them is refused.
func TestEnvDeployTimeEnvironmentConsumersRefused(t *testing.T) {
	for name, tc := range map[string]struct{ extra, env string }{
		"secret":        {"    secrets: [ver]\nsecrets:\n  ver:\n    environment: TAG\n", "TAG=1.0.0\n"},
		"config":        {"    configs: [ver]\nconfigs:\n  ver:\n    environment: TAG\n", "TAG=1.0.0\n"},
		"derived":       {"    secrets: [ver]\nsecrets:\n  ver:\n    environment: DERIVED\n", "TAG=1.0.0\nDERIVED=v${TAG}\n"},
		"secret-file":   {"    secrets: [ver]\nsecrets:\n  ver:\n    file: .env\n", "TAG=1.0.0\n"},
		"config-file":   {"    configs: [ver]\nconfigs:\n  ver:\n    file: ./.env\n", "TAG=1.0.0\n"},
		"inactive-file": {"  sleeping:\n    profiles: [sleep]\n    image: busybox:1\n    secrets: [ver]\nsecrets:\n  ver:\n    file: sub/../.env\n", "TAG=1.0.0\n"},
	} {
		t.Run(name, func(t *testing.T) {
			_, snapshot := envSnapshot(t, tc.extra, tc.env, "registry.example.com/app:${TAG}", "true")
			_, err := lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
			requireEnvRefusal(t, err, "variable-shared")
		})
	}
}

// S5-R2: an inactive service whose env_file is missing must not break the capture of
// an opted-in stack; only the rewrite stays unproven and is refused.
func TestEnvInactiveMissingFileKeepsCapture(t *testing.T) {
	f, _ := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
	source := lifecycleFile(t, f, "compose.yaml") + "  debug:\n    profiles: [debug]\n    image: busybox:1\n    env_file: debug.env\n"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	_, err = lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
	requireEnvRefusal(t, err, "variable-shared")
}
