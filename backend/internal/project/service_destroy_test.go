// Source: docklet-next/docs/design/stack-stop-service.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for the order, scope and refusals of a stack destroy and for shared Compose names.

package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/runtimeintent"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	usertypes "github.com/florianfinn/docklet-next/types/user"
)

func withEmptyDaemon(t *testing.T, svc *ProjectService) *ProjectService {
	t.Helper()
	require.NoError(t, svc.db.AutoMigrate(&runtimeintent.Row{}))
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, stopDaemon(t, []map[string]any{}, nil))}
	svc.initChildren(nil, nil)
	stubComposeDown(t, func(string) error { return nil })
	return svc
}

func requireDestroyed(t *testing.T, svc *ProjectService, id string, removeFiles bool) {
	t.Helper()
	_, err := svc.DestroyProject(t.Context(), id, removeFiles, false, usertypes.Actor{})
	require.NoError(t, err)
}

func stubComposeDown(t *testing.T, down func(name string) error) {
	t.Helper()
	previous := composeDownProject
	t.Cleanup(func() { composeDownProject = previous })
	composeDownProject = func(_ context.Context, model *compose.Project, _ bool) error { return down(model.Name) }
}

// destroyedVolumes records removals; the other methods are never used by a destroy.
type destroyedVolumes struct {
	StackVolumes
	removed *[]string
	err     error
}

func (d destroyedVolumes) DeleteVolume(_ context.Context, name string, force bool, _ usertypes.Actor) error {
	if force {
		return errors.New("forced")
	}
	if d.err == nil {
		*d.removed = append(*d.removed, name)
	}
	return d.err
}

type destroySetup struct {
	svc        *ProjectService
	root       string
	containers []map[string]any
	volumes    []map[string]any
	offline    bool
	downed     []string
	downErr    error
	removed    []string
}

func newDestroySetup(t *testing.T) *destroySetup {
	t.Helper()
	d := &destroySetup{}
	d.svc, d.root = runtimeIdentityFixture(t)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case d.offline:
			http.Error(w, `{"message":"synthetic outage"}`, http.StatusInternalServerError)
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_ = json.NewEncoder(w).Encode(d.containers)
		case strings.HasSuffix(r.URL.Path, "/volumes"):
			_ = json.NewEncoder(w).Encode(map[string]any{"Volumes": d.volumes})
		default:
			http.Error(w, `{"message":"no such object"}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(daemon.Close)
	d.svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, daemon)}
	d.svc.initChildren(nil, nil)
	d.svc.stackVolumes = destroyedVolumes{removed: &d.removed}
	stubComposeDown(t, func(name string) error { d.downed = append(d.downed, name); return d.downErr })
	return d
}

func (d *destroySetup) container(name, dir string) {
	d.containers = append(d.containers, map[string]any{"Id": name + filepath.Base(dir), "Names": []string{"/" + name}, "State": "running", "Labels": composeLabels(name, "app", "False", true, dir)})
}

func (d *destroySetup) volume(name, project string) {
	labels := map[string]string{}
	if project != "" {
		labels["com.docker.compose.project"] = project
	}
	d.volumes = append(d.volumes, map[string]any{"Name": name, "Labels": labels})
}

func (d *destroySetup) registered(t *testing.T, id string) bool {
	t.Helper()
	var count int64
	require.NoError(t, d.svc.db.Model(&Project{}).Where("id = ?", id).Count(&count).Error)
	return count == 1
}

const destroyCompose = "services:\n  app:\n    image: registry.example.com/app:1\n    volumes: [data:/data]\nvolumes:\n  data: {}\n"

func TestDestroyNeverRemovesTheProjectsDirectoryOrAnotherStack(t *testing.T) {
	d := newDestroySetup(t)
	inner := runtimeIdentityProject(t, d.svc, d.root, "inner", "group/inner", destroyCompose)
	group := runtimeIdentityProject(t, d.svc, d.root, "group", "group", destroyCompose)
	top := runtimeIdentityProject(t, d.svc, d.root, "top", ".", destroyCompose)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(filepath.Dir(d.root), link))
	above := &Project{ID: "above", Name: "above", Path: link, Status: ProjectStatusStopped}
	require.NoError(t, d.svc.db.Create(above).Error)
	for _, stack := range []*Project{top, group, above} {
		_, err := d.svc.DestroyProject(t.Context(), stack.ID, true, true, usertypes.Actor{})
		require.ErrorIs(t, err, common.ErrConflict, stack.ID)
		require.True(t, d.registered(t, stack.ID))
	}
	require.Empty(t, d.downed, "the refusal comes before the first effect")
	require.FileExists(t, filepath.Join(inner.Path, "compose.yaml"))

	_, err := d.svc.DestroyProject(t.Context(), group.ID, false, false, usertypes.Actor{})
	require.NoError(t, err)
	require.False(t, d.registered(t, group.ID))
	require.FileExists(t, filepath.Join(inner.Path, "compose.yaml"), "the folder is not hidden either")
	_, err = d.svc.DestroyProject(t.Context(), inner.ID, true, false, usertypes.Actor{})
	require.NoError(t, err)
	require.NoDirExists(t, inner.Path)
}

func TestDestroyNeverEmptiesTheProjectsDirectory(t *testing.T) {
	d := newDestroySetup(t)
	top := runtimeIdentityProject(t, d.svc, d.root, "destroy-project", ".", destroyCompose)
	require.NoError(t, d.svc.db.Model(top).Update("name", "top").Error)
	unregistered := filepath.Join(d.root, "unregistered.txt")
	require.NoError(t, os.WriteFile(unregistered, []byte("x"), 0o600))
	router := projectConflictRouter(t, d.svc)
	refused := sendDestroy(router, "0", []byte(`{"removeFiles":true}`))
	require.Equal(t, http.StatusConflict, refused.Code, refused.Body.String())
	require.FileExists(t, unregistered)
	require.True(t, d.registered(t, top.ID))

	d.volume("manual", "")
	require.NoError(t, os.WriteFile(filepath.Join(d.root, "compose.yaml"), []byte(strings.ReplaceAll(destroyCompose, "data: {}", "data: {name: manual}")), 0o600))
	answer := sendDestroy(router, "0", []byte(`{"removeVolumes":true}`))
	require.Equal(t, http.StatusOK, answer.Code, answer.Body.String())
	require.Contains(t, answer.Body.String(), "kept volumes that do not belong to this stack alone: manual")
	require.FileExists(t, unregistered)
	require.False(t, d.registered(t, top.ID))
}

// A shutdown cancels the context of a failing save; the former files return nevertheless.
func TestAFailedSaveIsRolledBackDuringShutdown(t *testing.T) {
	d := newDestroySetup(t)
	stack := runtimeIdentityProject(t, d.svc, d.root, "stack", "stack", destroyCompose)
	backup, cleanup, err := projects.BackupProjectDirectory(t.Context(), d.root, stack.Path, ".project-update-backup-*", projects.ProjectUpdateBackupScope{TopLevelFiles: true})
	require.NoError(t, err)
	defer cleanup()
	file := filepath.Join(stack.Path, "compose.yaml")
	require.NoError(t, os.WriteFile(file, []byte("half"), 0o600))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	journal := false
	require.ErrorIs(t, d.svc.handleProjectUpdateFailure(ctx, stack.ID, d.root, stack, backup, &journal, false, context.Canceled), context.Canceled)
	content, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, destroyCompose, string(content))
}

func TestDestroyStopsAtTheFirstFailureAndCanBeRepeated(t *testing.T) {
	d := newDestroySetup(t)
	stack := runtimeIdentityProject(t, d.svc, d.root, "stack", "stack", destroyCompose)
	d.volume("stack_data", "stack")
	untouched := func() {
		t.Helper()
		require.True(t, d.registered(t, stack.ID))
		require.FileExists(t, filepath.Join(stack.Path, "compose.yaml"))
		require.Empty(t, d.removed)
	}
	destroy := func() error {
		_, err := d.svc.DestroyProject(t.Context(), stack.ID, true, true, usertypes.Actor{})
		return err
	}
	d.offline = true
	require.Error(t, destroy())
	untouched()
	d.offline, d.downErr = false, errors.New("synthetic down failure")
	require.ErrorContains(t, destroy(), "synthetic down failure")
	untouched()
	d.downErr = nil
	d.svc.stackVolumes = destroyedVolumes{removed: &d.removed, err: errors.New("volume removal failed")}
	require.ErrorContains(t, destroy(), "volume removal failed")
	untouched()
	d.svc.stackVolumes = destroyedVolumes{removed: &d.removed, err: fmt.Errorf("volume in use: %w", errdefs.ErrConflict)}
	require.ErrorIs(t, destroy(), common.ErrConflict, "the caller may repeat it")
	untouched()
	d.svc.stackVolumes = destroyedVolumes{removed: &d.removed}

	// The files are gone and only the record is left, as after a failed transaction.
	require.NoError(t, os.RemoveAll(stack.Path))
	require.NoError(t, destroy())
	require.False(t, d.registered(t, stack.ID))
}

func TestDestroyKeepsTheRecordWhenFilesOrChecksFail(t *testing.T) {
	d := newDestroySetup(t)
	stack := runtimeIdentityProject(t, d.svc, d.root, "stack", "group/stack", destroyCompose)
	require.NoError(t, d.svc.db.Callback().Query().Before("gorm:query").Register("fail", func(tx *gorm.DB) {
		if len(tx.Statement.Selects) == 2 {
			_ = tx.AddError(errors.New("synthetic read failure"))
		}
	}))
	_, err := d.svc.DestroyProject(t.Context(), stack.ID, false, false, usertypes.Actor{})
	require.ErrorContains(t, err, "synthetic read failure")
	require.Empty(t, d.downed)
	require.NoError(t, d.svc.db.Callback().Query().Remove("fail"))

	stubComposeDown(t, func(string) error {
		require.NoError(t, os.RemoveAll(filepath.Dir(stack.Path)))
		return os.WriteFile(filepath.Dir(stack.Path), nil, 0o600)
	})
	_, err = d.svc.DestroyProject(t.Context(), stack.ID, true, false, usertypes.Actor{})
	require.Error(t, err, "the folder cannot be reached")
	require.True(t, d.registered(t, stack.ID))
}

func TestDestroyAcceptsAnArchivedStack(t *testing.T) {
	d := newDestroySetup(t)
	stack := runtimeIdentityProject(t, d.svc, d.root, "stack", "stack", destroyCompose)
	require.NoError(t, d.svc.db.Model(stack).Update("is_archived", true).Error)
	_, err := d.svc.DestroyProject(t.Context(), stack.ID, true, false, usertypes.Actor{})
	require.NoError(t, err)
	require.Equal(t, []string{"stack"}, d.downed)
	require.False(t, d.registered(t, stack.ID))
}

func TestDestroyRemovesOnlyVolumesOfThisStack(t *testing.T) {
	d := newDestroySetup(t)
	stack := runtimeIdentityProject(t, d.svc, d.root, "stack", "stack", `services:
  app:
    image: registry.example.com/app:1
    volumes: [data:/data, shared:/shared, manual:/manual, outside:/outside]
volumes:
  data: {}
  shared: {name: shared}
  manual: {name: manual}
  outside: {name: outside, external: true}
`)
	d.volume("stack_data", "stack")
	d.volume("shared", "other")
	d.volume("manual", "")
	d.volume("outside", "stack")
	d.volume("stack_former", "stack")
	d.volume("unrelated", "other")
	kept, err := d.svc.DestroyProject(t.Context(), stack.ID, false, true, usertypes.Actor{})
	require.NoError(t, err)
	require.Equal(t, []string{"stack_data"}, d.removed)
	require.Equal(t, []string{"manual", "outside", "shared", "stack_former"}, kept)
}

func TestDestroyWithoutAReadableComposeFile(t *testing.T) {
	d := newDestroySetup(t)
	stack := runtimeIdentityProject(t, d.svc, d.root, "stack", "stack", destroyCompose)
	require.NoError(t, d.svc.db.Model(stack).Update("compose_project_name", "named").Error)
	require.NoError(t, os.WriteFile(filepath.Join(stack.Path, "compose.yaml"), []byte("services: ["), 0o600))
	d.volume("named_data", "named")

	d.container("named", t.TempDir())
	_, err := d.svc.DestroyProject(t.Context(), stack.ID, true, true, usertypes.Actor{})
	require.ErrorIs(t, err, common.ErrConflict, "the name alone does not prove whose containers these are")
	require.Empty(t, d.downed)

	d.containers = nil
	d.container("named", stack.Path)
	kept, err := d.svc.DestroyProject(t.Context(), stack.ID, true, true, usertypes.Actor{})
	require.NoError(t, err)
	require.Equal(t, []string{"named"}, d.downed)
	require.Empty(t, d.removed, "only the file says whether a volume is external")
	require.Equal(t, []string{"named_data"}, kept)
	require.NoDirExists(t, stack.Path)
}

func requireDuplicate(t *testing.T, err error) {
	t.Helper()
	var problem *imageDTO.OperationError
	require.ErrorAs(t, err, &problem)
	require.Equal(t, http.StatusConflict, problem.GetStatus())
	require.NotNil(t, problem.Problem.Blocker)
	require.Equal(t, "compose.duplicate", problem.Problem.Blocker.Reason)
	require.Equal(t, "app", problem.Problem.Blocker.Name)
	require.Empty(t, problem.Problem.Blocker.PeerID)
}

func TestOnlyTheOwnerOfTheContainersActsUnderASharedName(t *testing.T) {
	d := newDestroySetup(t)
	named := "name: app\n" + destroyCompose
	second := runtimeIdentityProject(t, d.svc, d.root, "a-second", "second", named)
	first := runtimeIdentityProject(t, d.svc, d.root, "b-first", "first", named)
	require.NoError(t, d.svc.db.Model(&Project{}).Where("1 = 1").Update("compose_project_name", "app").Error)
	resolve := func(stack *Project) error {
		_, found, err := d.svc.ResolveRuntimeProjectIdentity(t.Context(), stack.ID, "")
		if err == nil {
			require.True(t, found)
		}
		return err
	}
	require.NoError(t, resolve(first), "without containers both may start")
	require.NoError(t, resolve(second))

	d.container("app", filepath.Join(first.Path, "nested"))
	d.volume("app_data", "app")
	require.NoError(t, resolve(first))
	requireDuplicate(t, resolve(second))
	_, err := d.svc.DestroyProject(t.Context(), second.ID, false, false, usertypes.Actor{})
	requireDuplicate(t, err)
	require.Empty(t, d.downed)

	// Containers from an unknown folder belong to the stack that shows them.
	d.containers = nil
	d.container("app", t.TempDir())
	require.NoError(t, resolve(second))
	requireDuplicate(t, resolve(first))

	d.containers = nil
	d.container("app", first.Path)
	kept, err := d.svc.DestroyProject(t.Context(), first.ID, true, true, usertypes.Actor{})
	require.NoError(t, err)
	require.Empty(t, d.removed, "the volumes may hold the data of the other stack")
	require.Equal(t, []string{"app_data"}, kept)
	d.containers = nil
	require.NoError(t, resolve(second))
}

func TestTheOwnerIsFoundByEverySpellingOfItsFolder(t *testing.T) {
	named := "name: app\n" + destroyCompose
	setup := func(t *testing.T, folder string) (d *destroySetup, check func(dir string)) {
		d = newDestroySetup(t)
		runtimeIdentityProject(t, d.svc, d.root, "a-other", "other", named)
		require.NoError(t, d.svc.db.Create(&Project{ID: "z-owner", Name: "owner", Path: folder, Status: ProjectStatusStopped}).Error)
		require.NoError(t, d.svc.db.Model(&Project{}).Where("1 = 1").Update("compose_project_name", "app").Error)
		return d, func(dir string) {
			t.Helper()
			d.containers = nil
			d.container("app", dir)
			_, _, err := d.svc.ResolveRuntimeProjectIdentity(t.Context(), "z-owner", "")
			require.NoError(t, err, dir)
			_, _, err = d.svc.ResolveRuntimeProjectIdentity(t.Context(), "a-other", "")
			requireDuplicate(t, err)
		}
	}
	write := func(t *testing.T, folder string) {
		require.NoError(t, os.MkdirAll(folder, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(folder, "compose.yaml"), []byte(named), 0o600))
	}
	t.Run("link", func(t *testing.T) {
		base := t.TempDir()
		write(t, filepath.Join(base, "real"))
		require.NoError(t, os.Symlink(filepath.Join(base, "real"), filepath.Join(base, "link")))
		_, check := setup(t, filepath.Join(base, "link"))
		check(filepath.Join(base, "link"))
		check(filepath.Join(base, "real"))
	})
	t.Run("host path", func(t *testing.T) {
		d, check := setup(t, "")
		folder := filepath.Join(d.root, "owner")
		write(t, folder)
		require.NoError(t, d.svc.db.Model(&Project{}).Where("id = 'z-owner'").Update("path", folder).Error)
		require.NoError(t, d.svc.settingsService.SetStringSetting(t.Context(), "projectsDirectory", d.root+":/srv/stacks"))
		check("/srv/stacks/owner")
		check("/srv/stacks/owner/repository")
	})
	t.Run("closest folder", func(t *testing.T) {
		d, check := setup(t, "")
		folder := filepath.Join(d.root, "other", "inner")
		write(t, folder)
		require.NoError(t, d.svc.db.Model(&Project{}).Where("id = 'z-owner'").Update("path", folder).Error)
		check(folder)
	})
	t.Run("unknown folder with an archived copy", func(t *testing.T) {
		d, check := setup(t, "")
		folder := filepath.Join(d.root, "owner")
		write(t, folder)
		require.NoError(t, d.svc.db.Model(&Project{}).Where("id = 'z-owner'").Update("path", folder).Error)
		require.NoError(t, d.svc.db.Model(&Project{}).Where("id = 'a-other'").Update("is_archived", true).Error)
		check("/somewhere/else")
	})
}

// The scan keeps the records of several moved folders, because it could be a missing mount.
func TestMovedStacksStayUsable(t *testing.T) {
	d := newDestroySetup(t)
	for _, folder := range []string{"one", "two"} {
		runtimeIdentityProject(t, d.svc, d.root, "a-"+folder, folder, destroyCompose)
		d.container(folder, filepath.Join(d.root, folder))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(d.root, "media"), 0o755))
	for _, folder := range []string{"one", "two"} {
		require.NoError(t, os.Rename(filepath.Join(d.root, folder), filepath.Join(d.root, "media", folder)))
	}
	require.NoError(t, d.svc.SyncProjectsFromFileSystem(t.Context()))
	var moved []Project
	require.NoError(t, d.svc.db.Where("path LIKE ?", "%/media/%").Find(&moved).Error)
	require.Len(t, moved, 2)
	require.True(t, d.registered(t, "a-one"), "the former records are still there")
	for _, stack := range moved {
		_, found, err := d.svc.ResolveRuntimeProjectIdentity(t.Context(), stack.ID, "")
		require.NoError(t, err)
		require.True(t, found)
	}
}

func TestDestroyAnswersNameTheReason(t *testing.T) {
	d := newDestroySetup(t)
	named := "name: app\n" + destroyCompose
	runtimeIdentityProject(t, d.svc, d.root, "destroy-project", "second", named)
	first := runtimeIdentityProject(t, d.svc, d.root, "first", "first", named)
	require.NoError(t, d.svc.db.Model(&Project{}).Where("1 = 1").Update("compose_project_name", "app").Error)
	d.container("app", first.Path)
	answer := sendDestroy(projectConflictRouter(t, d.svc), "0", nil)
	require.Equal(t, http.StatusConflict, answer.Code, answer.Body.String())
	require.Contains(t, answer.Body.String(), `"compose.duplicate"`)
}

func TestCreateAndDestroyWaitForARunningScan(t *testing.T) {
	d := newDestroySetup(t)
	stack := runtimeIdentityProject(t, d.svc, d.root, "stack", "stack", destroyCompose)
	for name, work := range map[string]func() error{
		"create": func() error {
			_, err := d.svc.CreateProject(t.Context(), "fresh", "services:\n  app:\n    image: registry.example.com/app:1\n", nil, projecttypes.CreateProjectWorkspaceManifest{}, nil, nil, nil, usertypes.Actor{})
			return err
		},
		"destroy": func() error {
			_, err := d.svc.DestroyProject(t.Context(), stack.ID, false, false, usertypes.Actor{})
			return err
		},
	} {
		before, err := os.ReadDir(d.root)
		require.NoError(t, err)
		d.svc.syncMu.Lock()
		done := make(chan error, 1)
		go func() { done <- work() }()
		select {
		case err := <-done:
			d.svc.syncMu.Unlock()
			t.Fatalf("%s did not wait: %v", name, err)
		case <-time.After(300 * time.Millisecond):
		}
		during, err := os.ReadDir(d.root)
		require.NoError(t, err)
		require.Len(t, during, len(before), name)
		require.True(t, name != "destroy" || d.registered(t, stack.ID))
		d.svc.syncMu.Unlock()
		require.NoError(t, <-done, name)
	}
}

func TestAStackOutsideTheProjectsDirectoryIsNotEditedElsewhere(t *testing.T) {
	d := newDestroySetup(t)
	stack := runtimeIdentityProject(t, d.svc, t.TempDir(), "stack", "stack", destroyCompose)
	namesake := runtimeIdentityProject(t, d.svc, d.root, "namesake", "stack-x", "services: {}\n")
	require.NoError(t, os.Rename(namesake.Path, filepath.Join(d.root, "stack")))
	content := "services:\n  app:\n    image: registry.example.com/app:2\n"
	_, err := d.svc.UpdateProject(t.Context(), stack.ID, nil, &content, nil, nil, usertypes.Actor{})
	require.ErrorIs(t, err, common.ErrProjectWorkspaceForbidden)
	tree, err := d.svc.GetProjectWorkspace(t.Context(), stack.ID)
	require.NoError(t, err)
	_, err = d.svc.UpdateProjectWorkspace(t.Context(), stack.ID, projecttypes.WorkspaceUpdateManifest{FileTreeRevision: tree.FileTreeRevision, FileChanges: []projecttypes.WorkspaceFileChange{{Operation: projecttypes.FileOpDelete, RelativePath: "data.txt"}}}, nil, usertypes.Actor{})
	require.ErrorIs(t, err, common.ErrProjectWorkspaceForbidden)
	_, err = d.svc.lifecycleInputs(t.Context(), stack)
	require.Error(t, err)
	var saved Project
	require.NoError(t, d.svc.db.First(&saved, "id = ?", stack.ID).Error)
	require.Equal(t, stack.Path, saved.Path)
	other, err := os.ReadFile(filepath.Join(d.root, "stack", "compose.yaml"))
	require.NoError(t, err)
	require.Equal(t, "services: {}\n", string(other))
}

func TestContainerStopFindsAStackWithAnUnusualName(t *testing.T) {
	d := newDestroySetup(t)
	require.NoError(t, d.svc.db.Create(&Project{ID: "stack", Name: "My App", Path: filepath.Join(d.root, "my-app")}).Error)
	require.NoError(t, d.svc.RecordContainerStopIntent(t.Context(), "id", "/myapp-app-1", "myapp", "2026-01-01T00:00:00Z"))
	var row runtimeintent.Row
	require.NoError(t, d.svc.db.First(&row).Error)
	require.Equal(t, "stack", row.ProjectID)
	require.Equal(t, map[string]string{"myapp": "stack"}, ComposeOwners([]Project{{ID: "stack", Name: "My App"}}))
}

// The folder of the other stack is missing: moved, or its share is not mounted. Its volumes stay.
func TestDestroyKeepsVolumesOfAStackThatIsNotMounted(t *testing.T) {
	d := newDestroySetup(t)
	named := "name: app\n" + destroyCompose
	here := runtimeIdentityProject(t, d.svc, d.root, "here", "here", named)
	away := runtimeIdentityProject(t, d.svc, d.root, "away", "share/app", named)
	require.NoError(t, d.svc.db.Model(&Project{}).Where("1 = 1").Update("compose_project_name", "app").Error)
	require.NoError(t, os.RemoveAll(away.Path))
	d.volume("app_data", "app")
	kept, err := d.svc.DestroyProject(t.Context(), here.ID, true, true, usertypes.Actor{})
	require.NoError(t, err)
	require.Empty(t, d.removed)
	require.Equal(t, []string{"app_data"}, kept)
}

// An archived stack owns containers from an unknown folder only when no other stack is left.
func TestArchivedStacksCanStillBeDestroyedTogether(t *testing.T) {
	d := newDestroySetup(t)
	named := "name: app\n" + destroyCompose
	first := runtimeIdentityProject(t, d.svc, d.root, "first", "first", named)
	second := runtimeIdentityProject(t, d.svc, d.root, "second", "second", named)
	require.NoError(t, d.svc.db.Model(&Project{}).Where("1 = 1").Updates(map[string]any{"compose_project_name": "app", "is_archived": true}).Error)
	d.container("app", "/somewhere/else")
	_, err := d.svc.DestroyProject(t.Context(), second.ID, false, false, usertypes.Actor{})
	requireDuplicate(t, err)
	_, err = d.svc.DestroyProject(t.Context(), first.ID, false, false, usertypes.Actor{})
	require.NoError(t, err)
}

// A stack that was invisible before the upgrade gets a random ID; the running one keeps its containers.
func TestANewNamesakeDoesNotTakeTheContainers(t *testing.T) {
	for _, id := range []string{"a-new", "z-new"} {
		t.Run(id, func(t *testing.T) {
			d := newDestroySetup(t)
			old := runtimeIdentityProject(t, d.svc, d.root, "m-old", "media/app", destroyCompose)
			young := runtimeIdentityProject(t, d.svc, d.root, id, "games/app", destroyCompose)
			require.NoError(t, d.svc.db.Model(&Project{}).Where("1 = 1").Update("name", "app").Error)
			require.NoError(t, d.svc.db.Model(old).Update("created_at", time.Now().Add(-time.Hour)).Error)
			d.container("app", old.Path)
			owner := func() string {
				t.Helper()
				owners, _, err := d.svc.projectComposeOwners(t.Context())
				require.NoError(t, err)
				byName, err := d.svc.GetProjectByComposeName(t.Context(), "app")
				require.NoError(t, err)
				require.Equal(t, owners["app"], byName.ID, "one answer everywhere")
				require.Equal(t, owners["app"], image.NewImageService(d.svc.db, nil, nil, nil, nil, nil, nil, nil).
					BuildProjectIDMap(t.Context(), []container.Summary{{Labels: map[string]string{"com.docker.compose.project": "app"}}})["app"])
				return byName.ID
			}
			require.Equal(t, old.ID, owner())
			// "A pp" is found only through the normalized names of all stacks.
			require.NoError(t, d.svc.db.Model(&Project{}).Where("1 = 1").Update("name", "A pp").Error)
			d.svc.composeNames.invalidate("app")
			require.Equal(t, old.ID, owner())
			require.NoError(t, os.RemoveAll(old.Path))
			d.svc.composeNames.invalidate("app")
			require.Equal(t, young.ID, owner(), "a record without a folder comes last")
		})
	}
}
