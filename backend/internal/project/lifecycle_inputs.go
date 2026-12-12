// Source: docklet-next/docs/design/images-updates.md
// Revision: 5a7a7ad39c1817a3d222bc84c0cf91d433d48f0d
// Retrieved: 2026-10-25
// License: Apache-2.0
// Deviations: M60 #844: capture inactive env_file consumers for opted-in snapshot proofs and guard owned env writes. Complete bounded Compose input capture and admitted revision-checked writes; M24 controlled writer seam and uncertain-effect propagation; M18 shared-image selection guard; #406 nested COMPOSE_FILE base refused as unsupported. M34 #548: recorded Compose environment inputs. #751: the outside-project pre-scan uses the loader's profiles; #757 its service references. Files beside the stack inside the projects directory are captured by hash only. #833: subfolder Compose base in lifecycle capture.

package project

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/loader"
	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	edits "github.com/florianfinn/docklet-next/backend/internal/project/children/update"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"go.getarcane.app/acfs"
	acfstypes "go.getarcane.app/acfs/types"
	updatertypes "go.getarcane.app/updater/types"
	"go.yaml.in/yaml/v4"
)

func (s *ProjectService) lifecycleStore() life.Store { return life.Store{DB: s.db} }
func lifecycleFailure(code string) error {
	status := 409
	switch code {
	case "update.invalid-target":
		status = 400
	case "update.target-not-found", "restore.not-found":
		status = 404
	case "update.persistence-failed", "update.deploy-failed", "update.unstable", "restore.deploy-failed":
		status = 500
	case "image.pull-failed", "image.tag-failed":
		status = 502
	case "update.check-unavailable":
		status = 503
	}
	return imageDTO.Failure(code, status)
}
func targetLifecycleIdentity(p *Project) string { return life.Hash([]any{p.ID, p.CreatedAt, p.Path}) }

// lifecycleLoadCompose is the capture loader; tests swap files between loads.
var lifecycleLoadCompose = projects.LoadComposeProject

func (s *ProjectService) lifecycleInputs(ctx context.Context, p *Project) (*life.Snapshot, error) {
	ctx = s.composeInputContext(ctx)
	if err := s.EnsureProjectPathUnderRoot(ctx, p, false); err != nil {
		return nil, lifecycleFailure("update.snapshot-unavailable")
	}
	ctx, input, err := s.resolvedProjectInputContext(ctx, p.Path)
	if err != nil {
		return nil, lifecycleFailure("update.snapshot-unavailable")
	}
	path, err := s.ResolveProjectComposeFile(ctx, p)
	if err != nil {
		return nil, lifecycleFailure("update.snapshot-unavailable")
	}
	primaryRel, relErr := filepath.Rel(p.Path, path)
	if relErr != nil || primaryRel == ".." || strings.HasPrefix(primaryRel, "../") {
		return nil, outsideFailure("")
	}
	source, readErr := (acfs.Root{Path: p.Path}).ReadFile(ctx, "/"+filepath.ToSlash(primaryRel))
	if errors.Is(readErr, os.ErrNotExist) {
		return nil, bindingFailure("", "file-missing")
	}
	if readErr != nil {
		return nil, lifecycleFailure("update.snapshot-unavailable")
	}
	var sourceDocument yaml.Node
	if yaml.Unmarshal(source, &sourceDocument) != nil {
		return nil, bindingFailure("", "unparsable")
	}
	if lifecycleYAMLHas(&sourceDocument, "include") || lifecycleYAMLHas(&sourceDocument, "extends") {
		return nil, bindingFailure("", "include-extends")
	}
	// The loader reads COMPOSE_PROFILES from this pinned input environment (no override here).
	// A COMPOSE_FILE selection or an override file can change a service's profiles and references, so then every
	// service and every config and secret is scanned.
	narrow := len(projects.ComposeFileEntriesFromEnv(input.Environment)) == 0 && projects.DetectComposeOverrideFile(p.Path) == "" &&
		narrowableSource(source, &sourceDocument)
	root, err := s.GetProjectsDirectory(ctx)
	if err != nil {
		return nil, lifecycleFailure("update.snapshot-unavailable")
	}
	// A projects directory reached through a link has two spellings of one tree.
	roots := []string{root}
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		roots = append(roots, real)
	}
	if outside, ok, err := outsideBindingInput(&sourceDocument, roots, filepath.Dir(path), p.Path, projects.ComposeProfilesFromEnv(input.Environment), narrow); err != nil {
		return nil, err
	} else if ok {
		return nil, outsideFailure(outside)
	}
	cfg := s.settingsService.GetSettingsOrDefaults(ctx)
	inject, _ := strconv.ParseBool(cfg.AutoInjectEnv.Value)
	// Each load collects its own dependencies, so the double read below also
	// compares which env files the model reads, not only the rendered model.
	load := func() (*compose.Project, []string, error) {
		var deps projectDTO.ComposeDependencies
		model, err := lifecycleLoadCompose(ctx, path, projects.NormalizeProjectName(p.Name), root, inject, s.projectPathMapper(ctx), nil, nil, false, &deps, nil, nil)
		// An opted-in rewrite must also prove consumers behind inactive profiles.
		// Capture their env_file inputs with the same loader before the private render.
		if err == nil {
			for _, svc := range model.AllServices() {
				if svc.Labels[envWriteLabel] != "true" {
					continue
				}
				// A failing all-profiles load only leaves the rewrite unproven (its private
				// render refuses); it never fails the capture for other operations.
				var allDeps projectDTO.ComposeDependencies
				if _, allErr := lifecycleLoadCompose(ctx, path, projects.NormalizeProjectName(p.Name), root, inject, s.projectPathMapper(ctx), nil, func(options *loader.Options) { options.Profiles = []string{"*"} }, false, &allDeps, nil, nil); allErr == nil {
					deps.EnvFiles = append(deps.EnvFiles, allDeps.EnvFiles...)
				}
				break
			}
		}
		envFiles := slices.Clone(deps.EnvFiles)
		slices.Sort(envFiles)
		return model, slices.Compact(envFiles), err
	}
	model, envFiles, err := load()
	if err != nil {
		return nil, lifecycleFailure("update.snapshot-unavailable")
	}
	// Every selected Compose file must remain inside the stack root (#833: a subfolder is inside).
	for _, selected := range model.ComposeFiles {
		rel, e := filepath.Rel(p.Path, selected)
		if e != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			return nil, outsideFailure("")
		}
	}
	// Unsupported include/multi-file compositions cannot claim complete capture.
	if len(model.ComposeFiles) != 1 {
		return nil, bindingFailure("", "multiple-compose-files")
	}
	paths := slices.Concat(model.ComposeFiles, envFiles)
	if !input.Recorded() {
		paths = append(paths, filepath.Join(p.Path, ".env"))
	}
	realProject, err := filepath.EvalSymlinks(p.Path)
	if err != nil {
		return nil, lifecycleFailure("update.snapshot-unavailable")
	}
	// Only env files may sit beside the stack: a config, secret or label file there
	// refuses, also when it resolves to a path an env file names or through a link.
	stackFile := func(file string) error {
		if !lifecyclePathWithin(p.Path, file) || lifecycleResolvesOutside(realProject, file) {
			return outsideFailure("")
		}
		paths = append(paths, file)
		return nil
	}
	for _, v := range model.Configs {
		if v.File != "" {
			if err := stackFile(v.File); err != nil {
				return nil, err
			}
		}
	}
	for _, v := range model.Secrets {
		if v.File != "" {
			if err := stackFile(v.File); err != nil {
				return nil, err
			}
		}
	}
	for _, service := range model.Services {
		for _, label := range service.LabelFiles {
			if !lifecyclePathWithin(p.Path, label) || lifecycleResolvesOutside(realProject, label) {
				return nil, outsideFailure("")
			}
		}
	}
	if input.Recorded() {
		paths = slices.DeleteFunc(paths, func(path string) bool { return slices.Contains(input.Paths, path) })
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	// Files beside the stack directory but inside the projects directory are
	// captured by hash only: never part of the writable set, never restored. A
	// path that lexically names the stack but resolves (as Compose opens it)
	// outside the stack is beside it too.
	read := func() ([]life.File, []life.ExternalInput, error) {
		var files []life.File
		var outside []life.ExternalInput
		total := 0
		for _, path := range paths {
			rel, e := filepath.Rel(p.Path, path)
			if e != nil || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) || lifecycleResolvesOutside(realProject, path) {
				entry, size, err := lifecycleOutsideInput(ctx, root, path, lifecycleInputBudget-int64(total))
				if err != nil {
					return nil, nil, err
				}
				total += int(size)
				outside = append(outside, entry)
				continue
			}
			content, e := (acfs.Root{Path: p.Path}).ReadFile(ctx, "/"+filepath.ToSlash(rel))
			present := true
			if errors.Is(e, os.ErrNotExist) && rel == ".env" {
				present = false
				content = nil
				e = nil
			}
			total += len(content)
			if e != nil || total > lifecycleInputBudget {
				return nil, nil, lifecycleFailure("update.snapshot-unavailable")
			}
			files = append(files, life.File{Path: filepath.ToSlash(rel), Content: content, Present: present})
		}
		return files, outside, nil
	}
	files, outside, err := read()
	if err != nil {
		return nil, err
	}
	next, nextEnvFiles, err := load()
	if err != nil || life.Hash(next) != life.Hash(model) || !slices.Equal(envFiles, nextEnvFiles) {
		return nil, lifecycleFailure("update.target-changed")
	}
	again, againOutside, err := read()
	if err != nil || life.Hash(files) != life.Hash(again) || !slices.Equal(outside, againOutside) {
		return nil, lifecycleFailure("update.target-changed")
	}
	// An include may resolve into a merged model while ComposeFiles lists only
	// its primary source; reject that source explicitly.
	primary, _ := filepath.Rel(p.Path, path)
	for _, f := range files {
		if f.Path == filepath.ToSlash(primary) {
			var document yaml.Node
			if yaml.Unmarshal(f.Content, &document) != nil {
				return nil, bindingFailure("", "unparsable")
			}
			if lifecycleYAMLHas(&document, "include") || lifecycleYAMLHas(&document, "extends") {
				return nil, bindingFailure("", "include-extends")
			}
		}
	}
	snapshot := &life.Snapshot{TargetID: p.ID, TargetIdentity: targetLifecycleIdentity(p), Files: files, Outside: outside, Model: model}
	for _, external := range input.External {
		snapshot.External = append(snapshot.External, life.ExternalInput{Path: external.Path, SHA256: external.SHA256})
	}
	snapshot.SavedRevision = lifecycleSavedRevision(snapshot)
	if err := s.checkLifecycleExternal(ctx, snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}
func lifecycleYAMLHas(n *yaml.Node, key string) bool {
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				return true
			}
		}
	}
	for _, c := range n.Content {
		if lifecycleYAMLHas(c, key) {
			return true
		}
	}
	return false
}

// lifecycleWriteFile keeps the confined in-place writer replaceable in fault tests.
var lifecycleWriteFile = func(ctx context.Context, rootPath, logicalPath string, data []byte, options acfs.WriteOptions) error {
	return acfs.Root{Path: rootPath}.Write(ctx, logicalPath, data, options)
}

func (s *ProjectService) lifecycleWrite(ctx context.Context, p *Project, current, desired *life.Snapshot, actor user.Actor) error {
	s.contentMu.Lock()
	defer s.contentMu.Unlock()
	var envGuard *envPathGuard
	for _, file := range desired.Files {
		if file.Path != ".env" {
			continue
		}
		unchanged := false
		for _, old := range current.Files {
			if old.Path == file.Path && old.Present == file.Present && bytes.Equal(old.Content, file.Content) {
				unchanged = true
			}
		}
		if unchanged {
			continue
		}
		var err error
		envGuard, err = openEnvPath(p.Path, true)
		if err != nil {
			return err
		}
		defer envGuard.close()
	}
	if err := s.checkLifecycleExternal(ctx, current, desired); err != nil {
		return err
	}
	fresh, err := s.lifecycleInputs(ctx, p)
	if err != nil || fresh.SavedRevision != current.SavedRevision {
		return lifecycleFailure("update.target-changed")
	}
	if actor.ID == "" || actor.ID == user.SystemUser.ID {
		return lifecycleFailure("update.invalid-target")
	}
	root, err := s.GetProjectsDirectory(ctx)
	if err != nil {
		return lifecycleFailure("update.target-changed")

	}
	for _, f := range desired.Files {
		if !f.Present {
			continue
		}
		if _, err := (acfs.Root{Path: root}).LogicalPath(p.Path); err != nil {
			return lifecycleFailure("update.target-changed")
		}
		if err := s.checkLifecycleExternal(ctx, current, desired); err != nil {
			return err
		}
		if guard, ok := ctx.Value(envPathGuardKey{}).(*envPathGuard); ok {
			if err := guard.verify(); err != nil {
				return err
			}
		}
		if envGuard != nil {
			if err := envGuard.verify(); err != nil {
				return err
			}
		}
		mode := os.FileMode(0600)
		entry, statErr := (acfs.Root{Path: p.Path}).Stat(ctx, "/"+f.Path, acfstypes.StatOptions{})
		if statErr == nil {
			if entry.IsSymlink || entry.IsDirectory {
				return lifecycleFailure("update.target-changed")
			}
			mode = os.FileMode(entry.UnixMode).Perm()
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return lifecycleFailure("update.target-changed")
		}
		if err := lifecycleBeforeRecoveryEffect(ctx); err != nil {
			return err
		}
		lifecycleMarkRecoveryEffect(ctx)
		if guard, ok := ctx.Value(envPathGuardKey{}).(*envPathGuard); ok {
			if err := guard.verify(); err != nil {
				return err
			}
		}
		if envGuard != nil {
			if err := envGuard.verify(); err != nil {
				return err
			}
		}
		if err := lifecycleWriteFile(ctx, p.Path, "/"+f.Path, f.Content, acfs.WriteOptions{Mode: mode, InPlace: true}); err != nil {
			if lifecycleUncertain(err) {
				return err
			}
			return lifecycleFailure("update.target-changed")
		}
		if f.Path == ".env" {
			if envGuard != nil {
				if err := envGuard.created(); err != nil {
					return err
				}
			}
			if guard, ok := ctx.Value(envPathGuardKey{}).(*envPathGuard); ok {
				if err := guard.created(); err != nil {
					return err
				}
			}
		}
	}
	for _, f := range desired.Files {
		if !f.Present {
			if err := s.checkLifecycleExternal(ctx, current, desired); err != nil {
				return err
			}
			if err := lifecycleBeforeRecoveryEffect(ctx); err != nil {
				return err
			}
			lifecycleMarkRecoveryEffect(ctx)
			if err := (acfs.Root{Path: p.Path}).Remove(ctx, "/"+f.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return lifecycleFailure("update.target-changed")
			}
		}
	}
	s.invalidateProjectCaches(p.ID)
	s.logProjectEvent(ctx, event.EventTypeProjectUpdate, p.ID, p.Name, actor, database.JSON{"action": "image_lifecycle_files", "expectedRevision": current.SavedRevision}, "could not record image lifecycle file write")
	return nil
}
func lifecycleVersionFiles(snapshot *life.Snapshot, selections []dto.ImageSelection, inject ...bool) (*life.Snapshot, error) {
	body, _ := json.Marshal(snapshot)
	var desired life.Snapshot
	if json.Unmarshal(body, &desired) != nil {
		return nil, bindingFailure("", "unparsable")
	}
	envSelections, err := lifecycleEnvVersionFiles(snapshot, &desired, selections, len(inject) > 0 && inject[0])
	if err != nil {
		return nil, err
	}
	changes := map[string]updatertypes.ServiceImageChange{}
	validations := map[string]updatertypes.ServiceImageChange{}
	for _, sel := range selections {
		if envSelections[sel.Service] {
			continue
		}
		svc, ok := snapshot.Model.Services[sel.Service]
		if !ok {
			return nil, bindingFailure(sel.Service, "unparsable")
		}
		if svc.Build != nil {
			return nil, bindingFailure(sel.Service, "build-service")
		}
		if refusal := referenceBindingFailure(sel.Service, sel.SourceReference); refusal != nil {
			return nil, refusal
		}
		if refusal := modelBindingFailure(snapshot, sel.Service); refusal != nil {
			return nil, refusal
		}
		// Rebuilds are validated against the literal field as well, but never saved.
		validations[sel.Service] = updatertypes.ServiceImageChange{ExpectedRef: sel.SourceReference, TargetRef: sel.SourceReference}
		if sel.Kind == "version" {
			changes[sel.Service] = updatertypes.ServiceImageChange{ExpectedRef: sel.SourceReference, TargetRef: sel.Reference}
		}
	}
	primary := lifecyclePrimaryPath(snapshot)
	found := false
	for i, f := range desired.Files {
		if f.Path == primary {
			// The resolved model cannot prove an interpolated source was literal. Only the
			// selected services are written; an unselected interpolated image stays as it is.
			var document yaml.Node
			if yaml.Unmarshal(f.Content, &document) != nil {
				return nil, bindingFailure("", "unparsable")
			}
			serviceMap := lifecycleYAMLField(document.Content[0], "services", 0)
			if serviceMap != nil {
				for j := 0; j+1 < len(serviceMap.Content); j += 2 {
					if _, selected := validations[serviceMap.Content[j].Value]; !selected {
						continue
					}
					image := lifecycleYAMLField(serviceMap.Content[j+1], "image", 0)
					if image != nil && strings.Contains(image.Value, "$") {
						return nil, referenceBindingFailure(serviceMap.Content[j].Value, image.Value)
					}
				}
			}
			_, _, err := edits.PrepareProjectServiceImages(f.Content, snapshot.Model, validations)
			if err != nil {
				return nil, writerBindingFailure(err)
			}
			updated := f.Content
			if len(changes) > 0 {
				updated, _, err = edits.PrepareProjectServiceImages(f.Content, snapshot.Model, changes)
			}
			if err != nil {
				return nil, writerBindingFailure(err)
			}
			desired.Files[i].Content = updated
			found = true
		}
	}
	if !found {
		return nil, bindingFailure("", "file-missing")
	}
	for _, sel := range selections {
		if sel.Kind == "version" {
			svc := desired.Model.Services[sel.Service]
			svc.Image = sel.Reference
			desired.Model.Services[sel.Service] = svc
		}
	}
	return &desired, nil
}
func lifecycleFilesEqual(a, b *life.Snapshot) bool {
	return bytes.Equal(mustLifecycleJSON(a.Files), mustLifecycleJSON(b.Files))
}
func mustLifecycleJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// Resolve only image source identity here. The existing literal-field writer
// remains responsible for proving that a selected field can be rewritten.
func lifecycleSharedImageSource(snapshot *life.Snapshot, services []string) error {
	if len(services) == 0 {
		return nil
	}
	primary := lifecyclePrimaryPath(snapshot)
	for _, file := range snapshot.Files {
		if file.Path != primary {
			continue
		}
		var document yaml.Node
		if yaml.Unmarshal(file.Content, &document) != nil || len(document.Content) != 1 {
			return bindingFailure("", "unparsable")
		}
		if err := lifecycleSharedImageSourceIn(&document, services); err != nil {
			return err
		}
	}
	return nil
}

// lifecycleSharedImageSourceIn checks an already parsed primary document.
func lifecycleSharedImageSourceIn(document *yaml.Node, services []string) error {
	serviceMap := lifecycleYAMLField(document.Content[0], "services", 0)
	if serviceMap == nil || serviceMap.Kind != yaml.MappingNode {
		return bindingFailure("", "unparsable")
	}
	images := map[string]*yaml.Node{}
	for i := 0; i+1 < len(serviceMap.Content); i += 2 {
		image := lifecycleYAMLField(serviceMap.Content[i+1], "image", 0)
		if image != nil && image.Kind == yaml.AliasNode {
			image = image.Alias
		}
		images[serviceMap.Content[i].Value] = image
	}
	for key, image := range images {
		if image == nil || !lifecycleServiceSelected(services, key) {
			continue
		}
		for other, candidate := range images {
			if other != key && image == candidate {
				return bindingFailure(key, "shared-image-anchor")
			}
		}
	}
	return nil
}

func lifecycleYAMLField(node *yaml.Node, key string, depth int) *yaml.Node {
	if node == nil || depth > 32 {
		return nil
	}
	if node.Kind == yaml.AliasNode {
		return lifecycleYAMLField(node.Alias, key, depth+1)
	}
	if node.Kind == yaml.SequenceNode {
		for _, child := range node.Content {
			if value := lifecycleYAMLField(child, key, depth+1); value != nil {
				return value
			}
		}
	}
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == "<<" {
				if value := lifecycleYAMLField(node.Content[i+1], key, depth+1); value != nil {
					return value
				}
			}
		}
	}
	return nil
}

// writerBindingFailure keeps the writer's scope: a refusal of one service's image
// source names that service; any other writer refusal concerns the whole document.
func writerBindingFailure(err error) *imageDTO.OperationError {
	var local *edits.ServiceSourceError
	if errors.As(err, &local) {
		return bindingFailure(local.Service, "unparsable")
	}
	return bindingFailure("", "unparsable")
}

// lifecycleWriterRefusals runs the admission writer's read-only check once for the
// given services of the primary Compose file (each as a rebuild of its own image).
func lifecycleWriterRefusals(snapshot *life.Snapshot, services []string) (map[string]*imageDTO.OperationError, *imageDTO.OperationError) {
	primary := lifecyclePrimaryPath(snapshot)
	for _, f := range snapshot.Files {
		if f.Path != primary {
			continue
		}
		changes := make(map[string]updatertypes.ServiceImageChange, len(services))
		for _, name := range services {
			image := snapshot.Model.Services[name].Image
			changes[name] = updatertypes.ServiceImageChange{ExpectedRef: image, TargetRef: image}
		}
		refusals, err := edits.ValidateProjectServiceImages(f.Content, snapshot.Model, changes)
		if err != nil {
			return nil, writerBindingFailure(err)
		}
		out := make(map[string]*imageDTO.OperationError, len(refusals))
		for name, refusal := range refusals {
			out[name] = writerBindingFailure(refusal)
		}
		return out, nil
	}
	return nil, bindingFailure("", "file-missing")
}
