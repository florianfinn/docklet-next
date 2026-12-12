// Source: docklet-next/issues/840
// Revision: b63a1241bbfbfbbe61c22bef2b959a78efe2667e
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original internal interpolation provenance carried with the loaded model.

package projects

import (
	"context"
	"encoding/json"
	compose "github.com/compose-spec/compose-go/v2/types"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

const interpolationSourcesKey = "x-docklet-interpolation-sources"

// attachInterpolationSources records selection at load time, never by a later file search.
// This reserved extension contains names and source paths only, never variable values.
func attachInterpolationSources(model *compose.Project, input *ResolvedInputs, overrides map[string]string) {
	sources := map[string]string{}
	for name, path := range input.EnvironmentSources {
		sources[name] = path
	}
	for name := range overrides {
		sources[name] = "external:"
	}
	if model.Extensions == nil {
		model.Extensions = compose.Extensions{}
	}
	model.Extensions[interpolationSourcesKey] = sources
}

// InterpolationSource returns the stack-relative source selected by the loader.
// Missing provenance (including old snapshots) cannot establish ownership.
func InterpolationSource(model *compose.Project, variable string) (path string, external bool) {
	body, _ := json.Marshal(model.Extensions[interpolationSourcesKey])
	sources := map[string]string{}
	_ = json.Unmarshal(body, &sources)
	raw, found := sources[variable]
	if !found {
		return "", true
	}
	external = strings.HasPrefix(raw, "external:")
	raw = strings.TrimPrefix(raw, "external:")
	relative, err := filepath.Rel(ModelStackRoot(model), raw)
	if err != nil || !filepath.IsLocal(relative) || len(relative) > 512 {
		return "", true
	}
	return filepath.ToSlash(relative), external
}

func (l *EnvLoader) mergeComposeEnvFilesInternal(ctx context.Context, envMap, injectionVars EnvMap) {
	onMerged := func(values EnvMap) {
		if l.autoInjectEnv {
			maps.Copy(injectionVars, values)
		}
	}
	mergeComposeEnvFilesInternal(ctx, l.workdir, envMap, func(path string, env EnvMap) (EnvMap, error) {
		values, err := parseProjectEnvFileExistingInternal(path, env)
		if err == nil {
			for key := range values {
				l.sources[key] = "external:" + path
			}
		}
		return values, err
	}, onMerged)
}

// ownedProjectEnv reports whether path is the stack's own .env: a regular, unlinked
// file directly in the stack directory, however that directory itself is reached.
func ownedProjectEnv(workdir, path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && filepath.Dir(path) == filepath.Clean(workdir)
}
