// Source: docklet-next/docs/design/runtime-control.md
// Revision: d4229b124f079376c959142b63235f6a739be2a9711e0228ec5a63ab552f8cf0
// Retrieved: 2026-10-19
// License: Apache-2.0
// Deviations: Fresh, read-only project identity for runtime control. M34 #548: recorded Compose environment inputs. M35 #558: ID-only targets read their own row. M64 #533: unreadable rows for an unresolved container parent.

package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	kit "go.getarcane.app/kit/pkg"
)

func (s *ProjectService) ResolveRuntimeProjectIdentity(ctx context.Context, projectID, composeName string) (projecttypes.Reference, bool, error) {
	ref, found, _, err := s.ResolveRuntimeProjectIdentityAcknowledged(ctx, projectID, composeName, "")
	return ref, found, err
}

// ID-only actions read fresh evidence from their target alone and refuse only
// when another stack with the same name owns the containers. A supplied name
// requires the full ownership scan; unreadable peers are skipped and duplicate
// names refuse. The contract-20 acknowledgement is accepted but never needed.
func (s *ProjectService) ResolveRuntimeProjectIdentityAcknowledged(ctx context.Context, projectID, composeName, _ string) (projecttypes.Reference, bool, *imageDTO.RuntimePeerOverrides, error) {
	ref, found, _, err := s.resolveRuntimeIdentity(ctx, projectID, composeName)
	return ref, found, nil, err
}

// ResolveRuntimeParentIdentity resolves a container's Compose label like
// ResolveRuntimeProjectIdentity. When no readable stack owns the label, it also
// returns every unreadable stack row that might own it (the W3 warning facts).
func (s *ProjectService) ResolveRuntimeParentIdentity(ctx context.Context, composeName string) (projecttypes.Reference, bool, []imageDTO.RuntimeIdentityPeer, error) {
	if composeName == "" {
		return projecttypes.Reference{}, false, nil, nil
	}
	return s.resolveRuntimeIdentity(ctx, "", composeName)
}

func (s *ProjectService) resolveRuntimeIdentity(ctx context.Context, projectID, composeName string) (projecttypes.Reference, bool, []imageDTO.RuntimeIdentityPeer, error) {
	ctx = s.composeInputContext(ctx)
	empty := projecttypes.Reference{}
	if projectID == "" && composeName == "" {
		return empty, false, nil, nil
	}
	var rows []Project
	query := s.db.WithContext(ctx)
	if projectID != "" && composeName == "" {
		query = query.Where("id = ?", projectID)
	}
	if err := query.Find(&rows).Error; err != nil {
		return empty, false, nil, fmt.Errorf("list runtime project identities: %w", err)
	}
	type evidence struct {
		row        *Project
		name, file string
	}
	all := make([]evidence, 0, len(rows))
	owners := map[string][]int{}
	var unreadable []imageDTO.RuntimeIdentityPeer
	match := -1
	for i := range rows {
		row := &rows[i]
		name, file, err := s.runtimeComposeEvidence(ctx, row)
		if err != nil {
			if row.ID == projectID {
				return empty, false, nil, fmt.Errorf("read runtime project identity: %w", runtimeUnreadableTargetFile(row.Path, err))
			}
			all = append(all, evidence{row: row})
			peer := imageDTO.RuntimeIdentityPeer{PeerID: row.ID, Name: imageDTO.RuntimeDisplayName(row.Name, row.ID), Reason: "compose.identity-unreadable", Archived: row.IsArchived}
			if file != "" {
				peer.Reason, peer.File = "compose.env-file-missing", runtimeIdentityDisplayFile(file)
			}
			unreadable = append(unreadable, peer)
			continue
		}
		all = append(all, evidence{row, name, file})
		if name != "" {
			owners[name] = append(owners[name], i)
			if projectID != "" && row.ID == projectID || projectID == "" && name == composeName {
				match = i
			}
		}
	}
	if match < 0 {
		return empty, false, unreadable, nil
	}
	current := all[match]
	// A recovered peer name is useful evidence but never authorizes that row as a target.
	if current.file != "" && projectID != "" {
		return empty, false, nil, fmt.Errorf("target service environment unavailable")
	}
	if composeName != "" && current.name != composeName {
		return empty, false, nil, nil
	}
	if composeName != "" && len(owners[current.name]) != 1 {
		peer := current
		for _, i := range owners[current.name] {
			if i != match {
				peer = all[i]
				break
			}
		}
		blocker := &imageDTO.RuntimeIdentityBlocker{Name: imageDTO.RuntimeDisplayName(peer.row.Name, peer.row.ID), PeerID: peer.row.ID, Archived: peer.row.IsArchived, Reason: "compose.duplicate", File: runtimeIdentityDisplayFile(peer.file)}
		return empty, false, nil, runtimeIdentityProblem(blocker)
	}
	if current.file != "" {
		return empty, false, nil, fmt.Errorf("target service environment unavailable")
	}
	if composeName == "" {
		if _, err := s.requireOwnContainers(ctx, current.row, current.name, false); err != nil {
			return empty, false, nil, err
		}
	}
	return projecttypes.Reference{ID: current.row.ID, Name: current.name}, true, nil, nil
}

func runtimeIdentityProblem(blocker *imageDTO.RuntimeIdentityBlocker) error {
	problem := imageDTO.Failure("runtime.target-unavailable", 409)
	problem.Problem.Blocker = imageDTO.SafeRuntimeIdentityBlocker(problem.Problem.Code, blocker)
	return problem
}

// Loader seams that tests count; production uses the real loaders. Tests that swap them must not run in parallel.
var (
	runtimeProjectInputs = (*ProjectService).resolvedProjectInputContext
	runtimeLoadIdentity  = projects.LoadComposeIdentity
)

// Both metadata discovery and executable selection use the same strict identity
// loader. Neither path uses a cache, prepares binds, or writes project files.
func (s *ProjectService) runtimeComposeEvidence(ctx context.Context, row *Project) (string, string, error) {
	ctx = s.composeInputContext(ctx)
	var inputErr error
	ctx, _, inputErr = runtimeProjectInputs(s, ctx, row.Path)
	if inputErr != nil {
		return "", "", inputErr
	}
	selected, err := s.ResolveProjectComposeFile(ctx, row)
	if err != nil {
		return "", "", err
	}
	settings := s.settingsService.GetSettingsOrDefaults(ctx)
	root, err := projects.GetProjectsDirectory(ctx, settings.ProjectsDirectory.Value)
	if err != nil {
		return "", "", err
	}
	autoInject := kit.ParseOrDefault(settings.AutoInjectEnv.Value, false, strconv.ParseBool)
	discovered, err := projects.DetectComposeFile(ctx, root, row.Path)
	if err != nil {
		return "", "", err
	}
	name := projects.NormalizeProjectName(row.Name)
	metadata, missing, err := runtimeLoadIdentity(ctx, discovered, name, root, autoInject)
	if err != nil {
		return "", runtimeMissingIdentityFile(row.Path, missing), err
	}
	model, executableMissing, err := runtimeLoadIdentity(ctx, selected, name, root, autoInject)
	if err != nil {
		return "", runtimeMissingIdentityFile(row.Path, executableMissing), err
	}
	if selected != discovered || model.Name == "" || metadata.Name == "" || model.Name != metadata.Name {
		return "", "", fmt.Errorf("project Compose identity differs between metadata and executable model")
	}
	missing = append(missing, executableMissing...)
	slices.Sort(missing)
	for _, path := range missing {
		relative, err := filepath.Rel(row.Path, path)
		if err == nil && imageDTO.SafeRuntimeFile(filepath.ToSlash(relative)) {
			return model.Name, filepath.ToSlash(relative), nil
		}
	}
	// An empty display path must not turn an unreadable target into an executable one.
	if len(missing) != 0 {
		return model.Name, "\x00", nil
	}
	return model.Name, "", nil
}

func runtimeIdentityDisplayFile(file string) string {
	if imageDTO.SafeRuntimeFile(file) {
		return file
	}
	return ""
}

func runtimeMissingIdentityFile(root string, paths []string) string {
	for _, path := range paths {
		relative, err := filepath.Rel(root, path)
		if err == nil && imageDTO.SafeRuntimeFile(filepath.ToSlash(relative)) {
			return filepath.ToSlash(relative)
		}
	}
	return ""
}

// runtimeUnreadableTargetFile names a file of the target stack the runtime user may not
// read (an env_file), so the refusal says which file instead of a generic target error.
// The name is stack-relative when it lies inside the stack, else the bare file name.
func runtimeUnreadableTargetFile(root string, err error) error {
	if errors.Is(err, common.ErrProjectEnvUnreadable) || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	pathErr, ok := errors.AsType[*fs.PathError](err)
	if !ok {
		return err
	}
	file := runtimeMissingIdentityFile(root, []string{pathErr.Path})
	if base := filepath.Base(pathErr.Path); file == "" && imageDTO.SafeRuntimeFile(base) {
		file = base
	}
	if file == "" {
		return err
	}
	return errors.Join(common.NewProjectFileUnreadable(os.Geteuid(), os.Getegid(), file), err)
}
