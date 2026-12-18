// Source: docklet-next/issues/880
// Revision: f3f48a1f9afb71beebd8b9efbd164dc03f4600d9
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 stack-root detail hint.

package details

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/florianfinn/docklet-next/backend/internal/project/children/listing"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/types/project"
	"go.yaml.in/yaml/v4"
)

// StackRootProjectHint describes a name mismatch only when the selected files,
// recorded environment, Docker labels and registered peers support it.
func StackRootProjectHint(ctx context.Context, projectsDir string, stack project.Record, registered func(context.Context) ([]project.Record, error)) *project.ComposeProjectHint {
	input, err := projects.ResolveComposeInputs(ctx, projectsDir, stack.Path, false)
	if err != nil {
		return nil
	}
	if _, explicit := input.Environment["COMPOSE_PROJECT_NAME"]; explicit {
		return nil
	}
	selection, err := projects.ComposeFileEnvSelection(projects.WithResolvedInputs(ctx, input), projectsDir, stack.Path)
	if err != nil || len(selection) == 0 || filepath.Clean(projects.StackRootForComposeFile(ctx, projectsDir, selection[0])) != filepath.Clean(stack.Path) {
		return nil
	}
	labels, err := projects.ComposeContainerLabels(ctx)
	if err != nil || len(labels) == 0 {
		return nil
	}
	peers, err := registered(ctx)
	if err != nil {
		return nil
	}
	hint := listing.DifferingComposeProjectName(stack, filepath.Dir(selection[0]), labels, peers)
	if hint == nil {
		return nil
	}
	for _, file := range selection {
		if !composeFileHasNoName(file) {
			return nil
		}
	}
	return hint
}

func composeFileHasNoName(path string) bool {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	decoder := yaml.NewDecoder(file)
	for {
		var document map[string]yaml.Node
		err := decoder.Decode(&document)
		if err != nil {
			return errors.Is(err, io.EOF)
		}
		if _, explicit := document["name"]; explicit {
			return false
		}
	}
}
