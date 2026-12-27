// Source: getarcaneapp/arcane/backend/internal/project/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; split from the adopted service; ordered destroy that stops on a failure, keeps foreign volumes and the projects directory.

package project

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"go.getarcane.app/acfs"
	"gorm.io/gorm"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/runtimeintent"
	policy "github.com/florianfinn/docklet-next/backend/internal/updater/children/policies"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	usertypes "github.com/florianfinn/docklet-next/types/user"
)

// downStack removes the containers and networks of a Compose project and acknowledges their stop.
func (s *ProjectService) downStack(ctx context.Context, stored Project, model *types.Project) error {
	defer s.eventService.BeginComposeSuppressionWindow(model.Name)()
	intents, err := s.projectStopIntents(ctx, stored, model.Name, model.ServiceNames())
	if err != nil {
		return err
	}
	if err := composeDownProject(ctx, model, false); err != nil {
		return fmt.Errorf("failed to bring down project: %w", err)
	}
	return runtimeintent.Record(ctx, s.db, intents, time.Now().UTC())
}

// DestroyProject removes a stack, also an archived one: containers, volumes, files, record. A failure
// leaves everything after it untouched, so the call can be repeated. It returns the volumes that
// were requested but kept, because nothing proves that they belong to this stack alone.
func (s *ProjectService) DestroyProject(ctx context.Context, projectID string, removeFiles, removeVolumes bool, user usertypes.Actor) ([]string, error) {
	ctx = s.composeInputContext(ctx)
	proj, err := s.GetProjectFromDatabaseByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	sharedFolder := s.sharedStackFolder(ctx, proj)
	if sharedFolder != nil && (removeFiles || !errors.Is(sharedFolder, common.ErrConflict)) {
		return nil, sharedFolder
	}

	model, _, loadErr := s.loadComposeProjectForProject(ctx, proj, nil)
	if loadErr != nil {
		slog.WarnContext(ctx, "destroying a project by its name because its compose file does not load", "projectId", projectID, "problem", projects.ClassifyLoadError(loadErr).String())
		model = &types.Project{Name: observedComposeName(*proj)}
	}
	duplicate, err := s.requireOwnContainers(ctx, proj, model.Name, loadErr != nil)
	if err != nil {
		return nil, err
	}
	if err := s.downStack(ctx, *proj, model); err != nil {
		return nil, err
	}
	if err := s.updateProjectStatus(ctx, projectID, ProjectStatusStopped); err != nil {
		return nil, err
	}
	var kept []string
	if removeVolumes {
		if kept, err = s.removeStackVolumes(ctx, model, loadErr == nil && !duplicate, user); err != nil {
			return kept, err
		}
	}

	// A folder scan between the record and the files would register the stack again.
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if removeFiles {
		// An imported project can live anywhere, so the removal is rooted at the
		// parent directory and names the project directory itself.
		_, statErr := os.Lstat(proj.Path)
		if !errors.Is(statErr, os.ErrNotExist) {
			if err := (acfs.Root{Path: filepath.Dir(proj.Path)}).RemoveAll(ctx, "/"+filepath.Base(proj.Path)); err != nil {
				return kept, projects.FilesystemError(ctx, "remove project directory", proj.Path, err)
			}
		}
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := policy.DeleteStack(tx, "0", projectID); err != nil {
			return err
		}
		return deleteProjectWithTags(tx, projectID)
	}); err != nil {
		return kept, fmt.Errorf("failed to delete project from database: %w", err)
	}
	if !removeFiles && sharedFolder == nil {
		s.quarantineStackFolder(ctx, proj)
	}
	s.invalidateProjectCaches(projectID)

	metadata := database.JSON{"action": "destroy", "projectID": projectID, "projectName": proj.Name, "removeFiles": removeFiles, "removeVolumes": removeVolumes}
	if len(kept) > 0 {
		metadata["keptVolumes"] = kept
	}
	s.logProjectEvent(ctx, event.EventTypeProjectDelete, projectID, proj.Name, user, metadata, "could not log project destroy action")
	return kept, nil
}

// quarantineStackFolder hides a kept folder from the next scan.
func (s *ProjectService) quarantineStackFolder(ctx context.Context, proj *Project) {
	projectsDir, err := s.GetProjectsDirectory(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Failed to resolve projects directory for quarantine", "error", err)
		return
	}
	if !projects.IsSafeSubdirectory(projectsDir, proj.Path) {
		return
	}
	trashName := fmt.Sprintf("%s%s-%d", projects.ArcaneTrashPrefix, filepath.Base(proj.Path), time.Now().Unix())
	if err := (acfs.Root{Path: filepath.Dir(proj.Path)}).Rename(ctx, "/"+filepath.Base(proj.Path), "/"+trashName); err != nil {
		slog.WarnContext(ctx, "Failed to quarantine project files", "path", proj.Path, "trashName", trashName, "error", err)
	}
}

// sharedStackFolder explains why the folder of a stack holds more than this stack. A Compose file in
// the projects directory makes the directory itself a stack.
func (s *ProjectService) sharedStackFolder(ctx context.Context, proj *Project) error {
	projectsDir, err := s.GetProjectsDirectory(ctx)
	if err != nil {
		return err
	}
	folder := realPath(proj.Path)
	if containsPath(folder, realPath(projectsDir)) {
		return common.Classify(common.ErrConflict, errors.New("the stack folder contains the projects directory; its files are never removed with the stack"))
	}
	var others []Project
	if err := s.db.WithContext(ctx).Select("id", "path").Where("id <> ?", proj.ID).Find(&others).Error; err != nil {
		return err
	}
	if slices.ContainsFunc(others, func(other Project) bool { return containsPath(folder, realPath(other.Path)) }) {
		return common.Classify(common.ErrConflict, errors.New("the stack folder contains another stack; its files are never removed with this one"))
	}
	return nil
}

// removeStackVolumes removes the volumes that this Compose project created and still declares as its
// own. Compose itself removes a declared volume by name, also when another project created it.
func (s *ProjectService) removeStackVolumes(ctx context.Context, model *types.Project, proven bool, user usertypes.Actor) (kept []string, err error) {
	cli, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return nil, err
	}
	list, err := cli.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list the volumes of the stack: %w", err)
	}
	declared := map[string]bool{}
	for _, volume := range model.Volumes {
		if !bool(volume.External) {
			declared[volume.Name] = true
		}
	}
	var remove []string
	for _, volume := range list.Items {
		created := volume.Labels["com.docker.compose.project"] == model.Name
		switch {
		case created && declared[volume.Name] && proven:
			remove = append(remove, volume.Name)
		case created || declared[volume.Name]:
			kept = append(kept, volume.Name)
		}
	}
	slices.Sort(kept)
	for _, name := range remove {
		if err := s.stackVolumes.DeleteVolume(ctx, name, false, user); err != nil {
			err = fmt.Errorf("remove volume %s: %w", name, err)
			if errdefs.IsConflict(err) {
				err = common.Classify(common.ErrConflict, err)
			}
			return kept, err
		}
	}
	return kept, nil
}
