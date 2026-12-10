// Source: docklet-next/issues/833
// Revision: f295fb4032f8521466d00f59cd9523842fccc28b
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original stack root rule for a COMPOSE_FILE selection in a subfolder.

package projects

import (
	"context"
	"os"
	"path/filepath"

	composetypes "github.com/compose-spec/compose-go/v2/types"
)

// StackRootForComposeFile returns the directory `docker compose` is run from for
// composeFile: the nearest ancestor inside projectsDirectory whose .env selects
// composeFile as its base COMPOSE_FILE entry, else the file's own directory.
// The root supplies .env and COMPOSE_*; the project directory stays the file's
// directory, as with `docker compose` run in the root.
func StackRootForComposeFile(ctx context.Context, projectsDirectory, composeFile string) string {
	start := filepath.Dir(filepath.Clean(composeFile))
	if pin, ok := ctx.Value(stackRootKey{}).(stackRootPin); ok && pin.file == canonicalPath(composeFile) {
		return pin.root
	}
	if projectsDirectory == "" {
		return start
	}
	boundary, err := filepath.Abs(filepath.Clean(projectsDirectory))
	if err != nil {
		return start
	}
	target := canonicalPath(composeFile)
	for dir := filepath.Dir(start); dir != boundary && IsSafeSubdirectory(boundary, dir); dir = filepath.Dir(dir) {
		if info, statErr := os.Stat(filepath.Join(dir, EffectiveEnvFileName)); statErr != nil || info.IsDir() {
			continue
		}
		if files := conventionalSelection(ctx, projectsDirectory, dir); len(files) > 0 && canonicalPath(files[0]) == target {
			return dir
		}
	}
	return start
}

// ModelStackRoot returns the stack root of a loaded model: the loader sets PWD
// to it (as `docker compose` run in the root does), WorkingDir is the base file's directory.
func ModelStackRoot(model *composetypes.Project) string {
	if root := model.Environment["PWD"]; root != "" {
		return root
	}
	return model.WorkingDir
}

// conventionalSelection is the COMPOSE_FILE selection of dir's own .env. The
// layout is a filesystem fact, so recorded env files never decide the root.
func conventionalSelection(ctx context.Context, projectsDirectory, dir string) []string {
	env, _, err := NewEnvLoader(projectsDirectory, dir, false).loadConventionalEnvironment(ctx)
	if err != nil {
		return nil
	}
	files, err := resolveComposeFileSelectionInternal(dir, env)
	if err != nil {
		return nil
	}
	return files
}

type stackRootKey struct{}
type stackRootPin struct{ file, root string }

// WithStackRoot pins root for composeFile, for loads that skip project env
// discovery (no projects directory) but must keep the root's semantics.
func WithStackRoot(ctx context.Context, composeFile, root string) context.Context {
	return context.WithValue(ctx, stackRootKey{}, stackRootPin{file: canonicalPath(composeFile), root: root})
}

func canonicalPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}
