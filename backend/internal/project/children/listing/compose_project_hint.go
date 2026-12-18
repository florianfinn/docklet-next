// Source: docklet-next/issues/880
// Revision: f3f48a1f9afb71beebd8b9efbd164dc03f4600d9
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 recognition of differing Compose project labels.

package listing

import (
	"path/filepath"
	"regexp"
	"slices"

	"github.com/docker/compose/v5/pkg/api"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/types/project"
)

var hintProjectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,127}$`)

// DifferingComposeProjectName supplies the detail hint from labels at the selected base directory.
func DifferingComposeProjectName(stack project.Record, baseDir string, labels []map[string]string, registered []project.Record) *project.ComposeProjectHint {
	if stack.Path == "" || baseDir == "" || filepath.Clean(stack.Path) == filepath.Clean(baseDir) {
		return nil
	}
	stored := projects.NormalizeProjectName(stack.Name)
	if !hintProjectName.MatchString(stored) {
		return nil
	}
	var observed string
	for _, label := range labels {
		dir, name := label[api.WorkingDirLabel], label[api.ProjectLabel]
		if dir == "" || filepath.Clean(dir) != filepath.Clean(baseDir) || name == "" || name == stored {
			continue
		}
		if observed != "" && name != observed {
			return nil
		}
		observed = name
	}
	if !hintProjectName.MatchString(observed) || slices.ContainsFunc(registered, func(other project.Record) bool {
		return other.ID != stack.ID && ObservedComposeName(other) == observed
	}) {
		return nil
	}
	return &project.ComposeProjectHint{Observed: observed, Stored: stored}
}
