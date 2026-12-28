// Source: docklet-next/docs/design/runtime-control.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original ownership of containers that several stacks could claim by Compose name.

package project

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/project/children/listing"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
)

// ComposeOwners maps every observed Compose name to the stack that shows its containers.
func ComposeOwners(rows []Project) map[string]string {
	return listing.ComposeProjectOwners(projectRecords(rows))
}

// sameNameStacks returns the other registered stacks with a Compose name. All of them can have data in
// the volumes with that name, also one whose folder is missing: its share may not be mounted.
func (s *ProjectService) sameNameStacks(ctx context.Context, id, name string) ([]Project, error) {
	var rows []Project
	if err := s.db.WithContext(ctx).Select("id", "name", "path", "compose_project_name", "is_archived", "created_at").Find(&rows).Error; err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(row Project) bool {
		return row.ID == id || observedComposeName(row) != name
	}), nil
}

// requireOwnContainers refuses an action by Compose name whose containers belong to another stack.
// Compose acts on every container with the name, so the second of two stacks with one name would
// replace, stop or remove the containers of the first. The folder that a container was started from
// decides; without a known folder one stack owns it, an archived one last. With proven set, a container
// from an unknown folder refuses, too. A record whose folder is missing owns no container: it cannot act,
// and the scan may keep it for long after a move. duplicate reports another record with the name.
func (s *ProjectService) requireOwnContainers(ctx context.Context, proj *Project, name string, proven bool) (duplicate bool, err error) {
	peers, err := s.sameNameStacks(ctx, proj.ID, name)
	if err != nil {
		return false, err
	}
	duplicate = len(peers) > 0
	peers = slices.DeleteFunc(peers, func(peer Project) bool { return projects.FolderGone(peer.Path) })
	stacks := append([]Project{*proj}, peers...)
	if len(peers) == 0 && !proven {
		return duplicate, nil
	}
	cli, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return duplicate, err
	}
	list, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", "com.docker.compose.project="+name)})
	if err != nil {
		return duplicate, err
	}
	folders := s.stackFolders(ctx, stacks)
	fallback := slices.DeleteFunc(slices.Clone(stacks), func(stack Project) bool { return stack.IsArchived })
	if len(fallback) == 0 {
		fallback = stacks
	}
	for _, c := range list.Items {
		if c.Labels["com.docker.compose.project"] != name {
			continue
		}
		owner := startedFrom(c, folders)
		if owner == "" && proven {
			return duplicate, common.Classify(common.ErrConflict, errors.New("the compose file cannot be read, and containers with the name of this stack were started from another folder"))
		}
		if owner == "" {
			owner = ComposeOwners(fallback)[name]
		}
		if owner != "" && owner != proj.ID {
			// The shared name is no secret to a user who may only see one of the stacks.
			return true, runtimeIdentityProblem(&imageDTO.RuntimeIdentityBlocker{Name: imageDTO.RuntimeDisplayName(name, proj.ID), Reason: "compose.duplicate"})
		}
	}
	return duplicate, nil
}

// stackFolders maps every folder of the stacks, as Docklet and as the host sees it, to its stack.
func (s *ProjectService) stackFolders(ctx context.Context, stacks []Project) map[string]string {
	folders := map[string]string{}
	mapper := s.projectPathMapper(ctx)
	for _, stack := range stacks {
		folders[realPath(stack.Path)] = stack.ID
		if mapper == nil {
			continue
		}
		if host, mapped, err := mapper.ContainerToHost(stack.Path); err == nil && mapped {
			folders[filepath.Clean(host)] = stack.ID
		}
	}
	return folders
}

// startedFrom returns the stack whose folder holds the working directory of a container; the closest
// one wins, because a stack folder can lie inside another.
func startedFrom(c container.Summary, folders map[string]string) (stack string) {
	dir := c.Labels["com.docker.compose.project.working_dir"]
	if dir == "" {
		return ""
	}
	dir = realPath(dir)
	closest := ""
	for folder, id := range folders {
		if len(folder) > len(closest) && containsPath(folder, dir) {
			closest, stack = folder, id
		}
	}
	return stack
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

// containsPath reports whether path is folder or lies below it.
func containsPath(folder, path string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && filepath.IsLocal(rel)
}

// requirePathUnderRoot refuses to write to a stack whose folder lies outside the projects directory,
// for example after the directory was changed while the stack still runs from its former folder.
func (s *ProjectService) requirePathUnderRoot(ctx context.Context, proj *Project) error {
	root, err := s.GetProjectsDirectory(ctx)
	if err != nil {
		return err
	}
	if projects.IsSafeSubdirectory(root, proj.Path) {
		return nil
	}
	return common.Classify(common.ErrProjectWorkspaceForbidden, errors.New("the stack folder lies outside the projects directory and cannot be edited"))
}
