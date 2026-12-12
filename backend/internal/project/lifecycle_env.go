// Source: docklet-next/issues/844
// Revision: 4085e2fc9bea02a0bf98188b63b37a79547579d1
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original opt-in interpolation rewrite with snapshot differential proof.

package project

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/loader"
	compose "github.com/compose-spec/compose-go/v2/types"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	dto "github.com/florianfinn/docklet-next/types/updater"
)

const envWriteLabel = "docklet.update.env-write"

func lifecycleEnvVersionFiles(snapshot, desired *life.Snapshot, selections []dto.ImageSelection, inject bool) (map[string]bool, error) {
	handled := map[string]bool{}
	document, err := lifecyclePrimaryDocument(snapshot)
	if err != nil {
		return nil, err
	}
	services := lifecycleYAMLField(document.Content[0], "services", 0)
	values := map[string]string{}
	selected := map[string]dto.ImageSelection{}
	for _, selection := range selections {
		selected[selection.Service] = selection
	}
	for _, selection := range selections {
		node := lifecycleYAMLField(lifecycleYAMLField(services, selection.Service, 0), "image", 0)
		if node == nil {
			continue
		}
		if node.Alias != nil {
			node = node.Alias
		}
		if !imageUsesInterpolation(node.Value) {
			continue
		}
		svc := snapshot.Model.Services[selection.Service]
		if svc.Build != nil {
			return nil, bindingFailure(selection.Service, "build-service")
		}
		if strings.Contains(svc.Image, "@") {
			return nil, bindingFailure(selection.Service, "digest-pinned")
		}
		shape, variable, ok := classifyImageVariable(node.Value)
		if !ok {
			return nil, bindingFailure(selection.Service, "variable-shape")
		}
		if svc.Labels[envWriteLabel] != "true" {
			return nil, modelBindingFailure(snapshot, selection.Service)
		}
		source := effectiveInterpolationSource(snapshot, node.Value, variable)
		if source.External || source.Path != "" && source.Path != ".env" || len(snapshot.External) > 0 || len(snapshot.Outside) > 0 {
			return nil, bindingFailure(selection.Service, "variable-external")
		}
		if source.State == "default" {
			if _, assigned := snapshot.Model.Environment[variable]; assigned {
				return nil, bindingFailure(selection.Service, "variable-external")
			}
		}
		if source.State != "default" && source.Path != ".env" {
			return nil, bindingFailure(selection.Service, "variable-external")
		}
		for name, peer := range snapshot.Model.AllServices() {
			other := lifecycleYAMLField(lifecycleYAMLField(services, name, 0), "image", 0)
			if other == nil {
				continue
			}
			if other.Alias != nil {
				other = other.Alias
			}
			tokens, _ := imageSubstitutions(other.Value)
			for _, token := range tokens {
				if token.variable == variable {
					if _, ok := selected[name]; !ok || peer.Labels[envWriteLabel] != "true" {
						return nil, bindingFailure(selection.Service, "variable-shared")
					}
				}
			}
		}
		if selection.SourceReference != svc.Image {
			return nil, lifecycleFailure("update.target-changed")
		}
		handled[selection.Service] = true
		if selection.Kind != "version" {
			continue
		}
		tag := selection.Reference[strings.LastIndex(selection.Reference, ":")+1:]
		value := tag
		if shape == "whole" {
			value, err = lifecycleVersionReference(selection.Service, svc.Image, tag)
			if err != nil {
				return nil, err
			}
		}
		if old, exists := values[variable]; exists && old != value {
			return nil, bindingFailure(selection.Service, "variable-shared")
		}
		values[variable] = value
	}
	if len(handled) == 0 {
		return handled, nil
	}
	// Missing root .env is writable only when the base file's directory already is the stack root.
	found := false
	for i, file := range desired.Files {
		if file.Path == ".env" {
			found = true
			if !file.Present && filepath.Dir(lifecyclePrimaryPath(snapshot)) != "." {
				return nil, bindingFailure("", "variable-external")
			}
			if err := checkEnvPath(projects.ModelStackRoot(snapshot.Model), !file.Present); err != nil {
				return nil, err
			}
			for variable, value := range values {
				file.Content, err = rewriteEnvAssignment(file.Content, variable, value)
				if err != nil {
					return nil, err
				}
			}
			if len(values) > 0 {
				file.Present = true
			}
			desired.Files[i] = file
		}
	}
	if !found {
		return nil, bindingFailure("", "variable-external")
	}
	if len(values) > 0 {
		envSelected := map[string]dto.ImageSelection{}
		for name := range handled {
			envSelected[name] = selected[name]
		}
		if err := proveEnvImages(snapshot, desired, envSelected, values, inject); err != nil {
			return nil, err
		}
	}
	return handled, nil
}

// Both renders use private copies, including env_file inputs and disabled profiles.
func renderEnvSnapshot(snapshot *life.Snapshot, inject bool) (*compose.Project, error) {
	dir, err := os.MkdirTemp("", "docklet-env-proof-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	root := filepath.Join(dir, "stack")
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	for _, file := range snapshot.Files {
		if !filepath.IsLocal(file.Path) {
			return nil, bindingFailure("", "variable-external")
		}
		if !file.Present {
			continue
		}
		path := filepath.Join(root, file.Path)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		if err = os.WriteFile(path, []byte(strings.ReplaceAll(string(file.Content), projects.ModelStackRoot(snapshot.Model), root)), 0600); err != nil {
			return nil, err
		}
	}
	model, err := projects.LoadComposeProject(context.Background(), filepath.Join(root, lifecyclePrimaryPath(snapshot)), snapshot.Model.Name, dir, inject, nil, nil, func(options *loader.Options) { options.Profiles = []string{"*"} }, false, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	// Rebase runtime paths before comparing models; provenance and interpolation inputs
	// are not effective Compose configuration and necessarily change with the assignment.
	body, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	body = []byte(strings.ReplaceAll(string(body), root, projects.ModelStackRoot(snapshot.Model)))
	var normalized compose.Project
	if err = json.Unmarshal(body, &normalized); err != nil {
		return nil, err
	}
	// Disabled services are excluded by Project.MarshalJSON, so retain them explicitly.
	disabled, _ := json.Marshal(model.DisabledServices)
	disabled = []byte(strings.ReplaceAll(string(disabled), root, projects.ModelStackRoot(snapshot.Model)))
	_ = json.Unmarshal(disabled, &normalized.DisabledServices)
	delete(normalized.Extensions, "x-docklet-interpolation-sources")
	// Environment is not serialised, yet Compose reads it at deploy time (secrets and
	// configs with an environment source), so the proof compares it explicitly.
	normalized.Environment = map[string]string{}
	for key, value := range model.Environment {
		normalized.Environment[key] = strings.ReplaceAll(value, root, projects.ModelStackRoot(snapshot.Model))
	}
	return &normalized, nil
}

func proveEnvImages(before, after *life.Snapshot, selected map[string]dto.ImageSelection, rewritten map[string]string, inject bool) error {
	original, err := renderEnvSnapshot(before, inject)
	if err != nil {
		return bindingFailure("", "variable-shared")
	}
	desired, err := renderEnvSnapshot(after, inject)
	if err != nil {
		return bindingFailure("", "variable-shared")
	}
	for name, selection := range selected {
		svc, exists := desired.Services[name]
		if !exists || svc.Image != selection.Reference {
			return bindingFailure(name, "variable-shared")
		}
		old := original.Services[name]
		svc.Image = old.Image
		desired.Services[name] = svc
	}
	// Name a service whose non-image configuration would also change, including inactive profiles.
	originalServices, desiredServices := original.AllServices(), desired.AllServices()
	for _, name := range slices.Sorted(maps.Keys(originalServices)) {
		if life.Hash(originalServices[name]) != life.Hash(desiredServices[name]) {
			return bindingFailure(name, "variable-shared")
		}
	}
	if life.Hash(original) != life.Hash(desired) || life.Hash(original.DisabledServices) != life.Hash(desired.DisabledServices) {
		return bindingFailure("", "variable-shared")
	}
	// A secret or config that mounts a rewritten file would change its content too.
	if mountsRewrittenFile(before, after, desired) {
		return bindingFailure("", "variable-shared")
	}
	// Only the rewritten keys may change; a derived or deploy-time consumer causes refusal.
	for key := range rewritten {
		for _, secret := range desired.Secrets {
			if secret.Environment == key {
				return bindingFailure("", "variable-shared")
			}
		}
		for _, config := range desired.Configs {
			if config.Environment == key {
				return bindingFailure("", "variable-shared")
			}
		}
		delete(original.Environment, key)
		delete(desired.Environment, key)
	}
	if life.Hash(original.Environment) != life.Hash(desired.Environment) {
		return bindingFailure("", "variable-shared")
	}
	return nil
}

func (s *ProjectService) lifecycleEnvAutoInject(ctx context.Context) bool {
	cfg := s.settingsService.GetSettingsOrDefaults(ctx)
	enabled, _ := strconv.ParseBool(cfg.AutoInjectEnv.Value)
	return enabled
}

func lifecycleEnvEligibility(snapshot *life.Snapshot, service string, inject bool) error {
	document, err := lifecyclePrimaryDocument(snapshot)
	if err != nil {
		return err
	}
	services := lifecycleYAMLField(document.Content[0], "services", 0)
	image := lifecycleYAMLField(lifecycleYAMLField(services, service, 0), "image", 0)
	if image == nil {
		return modelBindingFailure(snapshot, service)
	}
	if image.Alias != nil {
		image = image.Alias
	}
	_, variable, ok := classifyImageVariable(image.Value)
	if !ok {
		return modelBindingFailure(snapshot, service)
	}
	selections := []dto.ImageSelection{}
	for name, svc := range snapshot.Model.AllServices() {
		other := lifecycleYAMLField(lifecycleYAMLField(services, name, 0), "image", 0)
		if other == nil {
			continue
		}
		if other.Alias != nil {
			other = other.Alias
		}
		tokens, _ := imageSubstitutions(other.Value)
		for _, token := range tokens {
			if token.variable == variable {
				target, err := lifecycleVersionReference(name, svc.Image, "docklet-proof")
				if err != nil {
					return err
				}
				selections = append(selections, dto.ImageSelection{Service: name, SourceReference: svc.Image, Reference: target, Kind: "version"})
				break
			}
		}
	}
	_, err = lifecycleVersionFiles(snapshot, selections, inject)
	return err
}

// mountsRewrittenFile reports whether any secret or config file source is a file whose
// bytes the rewrite changes, by cleaned path or by host file identity (links included).
func mountsRewrittenFile(before, after *life.Snapshot, desired *compose.Project) bool {
	root := projects.ModelStackRoot(before.Model)
	changed := []string{}
	for _, file := range after.Files {
		for _, old := range before.Files {
			if old.Path == file.Path && (old.Present != file.Present || !bytes.Equal(old.Content, file.Content)) {
				changed = append(changed, filepath.Join(root, file.Path))
			}
		}
	}
	sources := []string{}
	for _, secret := range desired.Secrets {
		sources = append(sources, secret.File)
	}
	for _, config := range desired.Configs {
		sources = append(sources, config.File)
	}
	for _, source := range sources {
		if source == "" {
			continue
		}
		source = filepath.Clean(source)
		info, statErr := os.Stat(source)
		for _, path := range changed {
			if source == filepath.Clean(path) {
				return true
			}
			if other, err := os.Stat(path); statErr == nil && err == nil && os.SameFile(info, other) {
				return true
			}
		}
	}
	return false
}
