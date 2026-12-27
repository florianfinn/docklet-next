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

// requireOwnContainers refuses an action by Compose name whose containers belong to another stack.
// Compose acts on every container with the name, so the second of two stacks with one name would
// replace, stop or remove the containers of the first. The folder that a container was started from
// decides; without a known folder the stack that shows the container owns it. With proven set, a
// container from an unknown folder refuses, too. duplicate reports another stack with the name.
func (s *ProjectService) requireOwnContainers(ctx context.Context, proj *Project, name string, proven bool) (duplicate bool, err error) {
	var rows []Project
	if err := s.db.WithContext(ctx).Select("id", "name", "path", "compose_project_name").Find(&rows).Error; err != nil {
		return false, err
	}
	stacks := []Project{*proj}
	for _, row := range rows {
		if row.ID != proj.ID && observedComposeName(row) == name {
			stacks, duplicate = append(stacks, row), true
		}
	}
	if !duplicate && !proven {
		return false, nil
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
	for _, c := range list.Items {
		if c.Labels["com.docker.compose.project"] != name {
			continue
		}
		owner := startedFrom(c, folders)
		if owner == "" && proven {
			return duplicate, common.Classify(common.ErrConflict, errors.New("the compose file cannot be read, and containers with the name of this stack were started from another folder"))
		}
		if owner == "" {
			owner = ComposeOwners(stacks)[name]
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
