// Source: docklet-next/issues/840
// Revision: b63a1241bbfbfbbe61c22bef2b959a78efe2667e
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original variable shape, effective loader source and drift regression tests.

package project

import (
	"context"
	"encoding/json"
	"fmt"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageVariableShapes(t *testing.T) {
	for _, expression := range []string{"${V}", "$V", "${V:-d}", "${V-d}", "${V:?e}", "${V?e}"} {
		for _, prefix := range []string{"", "registry.example.com:5000/repo:"} {
			source := prefix + expression
			t.Run(source, func(t *testing.T) {
				shape, variable, ok := classifyImageVariable(source)
				require.True(t, ok)
				require.Equal(t, "V", variable)
				expected := "whole"
				if prefix != "" {
					expected = "tag"
				}
				require.Equal(t, expected, shape)
				require.True(t, imageUsesInterpolation(source))
			})
		}
	}
	for _, source := range []string{"$$V", "${V}${V}", "${A}/${B}", "repo:v${V}", "${V:-${W}}", "repo:${V}@sha256:abc", "${V", "${V:bad}", "${V:+other}", "${V+other}", "repo:${V}/tail"} {
		t.Run(source, func(t *testing.T) { _, _, ok := classifyImageVariable(source); require.False(t, ok) })
	}
	require.False(t, imageUsesInterpolation("repo:$$V"))
	require.False(t, imageUsesInterpolation("repo:literal"))
	require.True(t, imageUsesInterpolation("${A}/${B}"))
	require.True(t, imageUsesInterpolation("repo:v${V}"))
	require.Equal(t, "digest-pinned", referenceBindingFailure("app", "repo:${V}@sha256:abc").Problem.Binding.Reason)
}

func TestImageVariableEffectiveSource(t *testing.T) {
	for _, tc := range []struct {
		name, rootEnv, sibling, overlay, recorded, expression, state, path string
		external                                                           bool
	}{
		{name: "root selection", rootEnv: "V=1\n", sibling: "V=2\n", expression: "${V}", state: "assigned", path: ".env"},
		{name: "ignored sibling", sibling: "V=2\n", expression: "${V:-1}", state: "default"},
		{name: "sibling without root", sibling: "V=2\n", expression: "${V}", state: "assigned", path: ".env"},
		{name: "default", expression: "${V:-1}", state: "default"},
		{name: "empty fallback", rootEnv: "V=\n", expression: "${V:-1}", state: "default"},
		{name: "empty explicit", rootEnv: "V=\n", expression: "${V-1}", state: "empty", path: ".env"},
		{name: "unset", expression: "${V}", state: "unset"},
		{name: "overlay", rootEnv: "V=1\nCOMPOSE_ENV_FILES=overlay.env\n", overlay: "V=2\n", expression: "${V}", state: "assigned", path: "overlay.env", external: true},
		{name: "recorded", recorded: "V=2\n", expression: "${V}", state: "assigned", path: "recorded.env", external: true},
		{name: "dotenv quoting duplicate export CRLF", rootEnv: "V=old\r\nexport V='2'\r\n", expression: "${V}", state: "assigned", path: ".env"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			stack := filepath.Join(root, "stack")
			dir := filepath.Join(stack, "repo")
			require.NoError(t, os.MkdirAll(dir, 0700))
			file := filepath.Join(dir, "compose.yaml")
			// A valid constant image lets unset and empty inputs be inspected as loader metadata.
			require.NoError(t, os.WriteFile(file, []byte("services:\n  app:\n    image: registry.example.com/app:1\n"), 0600))
			rootEnv := "COMPOSE_FILE=repo/compose.yaml\n" + tc.rootEnv
			if tc.name != "sibling without root" {
				require.NoError(t, os.WriteFile(filepath.Join(stack, ".env"), []byte(rootEnv), 0600))
			}
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte(tc.sibling), 0600))
			if tc.overlay != "" {
				require.NoError(t, os.WriteFile(filepath.Join(stack, "overlay.env"), []byte(tc.overlay), 0600))
			}
			ctx := context.Background()
			if tc.recorded != "" {
				envFile := filepath.Join(stack, "recorded.env")
				require.NoError(t, os.WriteFile(envFile, []byte(tc.recorded), 0600))
				ctx = projects.WithComposeContainerLabels(ctx, func(context.Context) ([]map[string]string, error) {
					return []map[string]string{{"com.docker.compose.project.working_dir": dir, "com.docker.compose.project.config_files": file, projects.EnvironmentFileLabel: envFile}}, nil
				})
			}
			model, err := projects.LoadComposeProject(ctx, file, "example", root, false, nil, nil, nil, false, nil, nil, nil)
			require.NoError(t, err)
			snapshot := &life.Snapshot{Model: model}
			body, err := json.Marshal(snapshot)
			require.NoError(t, err)
			var restored life.Snapshot
			require.NoError(t, json.Unmarshal(body, &restored))
			source := effectiveInterpolationSource(&restored, tc.expression, "V")
			require.Equal(t, interpolationSource{Path: tc.path, State: tc.state, External: tc.external}, source)
			if strings.Contains(tc.name, "duplicate") {
				require.Equal(t, "2", model.Environment["V"])
			}
		})
	}
}

func TestImageVariableBindingMetadata(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("V=1\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: registry.example.com/app:${V}\n  worker:\n    image: registry.example.com/worker:v${V}\n"), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	failure := modelBindingFailure(snapshot, "app")
	var problem *imageDTO.OperationError
	require.ErrorAs(t, failure, &problem)
	binding := referenceBindingFailure("app", "registry.example.com/app:${V}").Problem.Binding
	require.Equal(t, "tag", binding.Shape)
	require.Equal(t, "V", binding.Variable)
	document, err := lifecyclePrimaryDocument(snapshot)
	require.NoError(t, err)
	actual := modelBindingFailureIn(snapshot, document, "app")
	require.ErrorContains(t, actual, "operation")
	// The public error remains neutral; structured details carry only names and paths.
	require.Equal(t, "variable-reference", actual.(*imageDTO.OperationError).Problem.Binding.Reason)
	require.Equal(t, ".env", actual.(*imageDTO.OperationError).Problem.Binding.Path)
	require.Equal(t, []string{"worker"}, actual.(*imageDTO.OperationError).Problem.Binding.SharedWith)
}

func TestImageVariableRefusedShapeStillGuardsDrift(t *testing.T) {
	for _, source := range []string{"registry.example.com/app:v${V:-1}", "${A:-registry.example.com}/${B:-app:1}"} {
		t.Run(source, func(t *testing.T) {
			f := driftFixture(t)
			require.Equal(t, "variable-shape", referenceBindingFailure("app", source).Problem.Binding.Reason)
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: "+source+"\n"), 0600))
			lifecycleCode(t, f.service.requireImageDriftAccepted(t.Context(), f.project.ID, nil, nil, ""), "compose.image-drift")
		})
	}
}

func TestImageVariableExternalBinding(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("COMPOSE_ENV_FILES=overlay.env\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "overlay.env"), []byte("V=1\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: registry.example.com/app:${V}\n"), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	var failure *imageDTO.OperationError
	require.ErrorAs(t, modelBindingFailure(snapshot, "app"), &failure)
	require.Equal(t, "variable-external", failure.Problem.Binding.Reason)
	require.Empty(t, failure.Problem.Binding.Path)
	require.Empty(t, failure.Problem.Binding.TargetValue)
}

// S2-R3: a digest pin resolved from the .env stays digest-pinned, so no rewrite can drop it.
func TestImageVariableResolvedDigestStaysPinned(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("IMG=registry.example.com/app:1@sha256:"+strings.Repeat("a", 64)+"\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: ${IMG}\n"), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	var failure *imageDTO.OperationError
	require.ErrorAs(t, modelBindingFailure(snapshot, "app"), &failure)
	require.Equal(t, "digest-pinned", failure.Problem.Binding.Reason)
}

func TestImageVariableSharedWithBoundedPreview(t *testing.T) {
	f := newLifecycleFixture(t)
	source := "services:\n  app:\n    image: registry.example.com/app:${V}\n"
	for i := 9; i >= 0; i-- {
		source += fmt.Sprintf("  peer%d:\n    image: registry.example.com/peer:${V}\n", i)
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("V=1\n"), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	var problem *imageDTO.OperationError
	require.ErrorAs(t, modelBindingFailure(snapshot, "app"), &problem)
	require.Equal(t, []string{"peer0", "peer1", "peer2", "peer3", "peer4", "peer5", "peer6", "peer7"}, problem.Problem.Binding.SharedWith)
}
