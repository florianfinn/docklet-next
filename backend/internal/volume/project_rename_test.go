// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original stack rename and rename recovery tests with real services and a fake daemon.

package volume

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/kv"
	"github.com/florianfinn/docklet-next/backend/internal/project"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/policies"
	"github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/restore"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	dto "github.com/florianfinn/docklet-next/types/backup"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/florianfinn/docklet-next/types/user"
	volumetypes "github.com/florianfinn/docklet-next/types/volume"
)

// stackRename is a stopped stack "web" with one volume "web_data" on a fake daemon.
type stackRename struct {
	mu       sync.Mutex
	volumes  map[string]map[string]string
	created  int
	uncopied string
	onCopy   func()
	failList bool
	// failVolumes refuses only the volume list, like a restrictive socket proxy.
	failVolumes bool
	db          *database.DB
	projects    *project.ProjectService
	svc         *VolumeService
	kv          *kv.KVService
	dir         string
}

func (f *stackRename) serve(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		name := path[strings.LastIndex(path, "/")+1:]
		switch {
		case strings.HasSuffix(path, "/_ping"):
			_, _ = io.WriteString(w, "OK")
		case strings.HasSuffix(path, "/version"):
			_, _ = io.WriteString(w, `{"ApiVersion":"1.41","MinAPIVersion":"1.24","Version":"24.0.0"}`)
		case strings.HasSuffix(path, "/info"):
			_, _ = io.WriteString(w, `{}`)
		case strings.HasSuffix(path, "/containers/json"):
			if f.failList {
				w.WriteHeader(500)
			}
			_ = json.NewEncoder(w).Encode([]container.Summary{})
		case strings.HasSuffix(path, "/containers/create"):
			f.created++
			_, _ = fmt.Fprintf(w, `{"Id":"helper-%d"}`, f.created)
		case strings.Contains(path, "/containers/") && strings.HasSuffix(path, "/json"):
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"message":"not found"}`)
		case strings.HasSuffix(path, "/start"):
			w.WriteHeader(204)
		case strings.HasSuffix(path, "/wait"):
			_, _ = io.WriteString(w, `{"StatusCode":0}`)
		case strings.HasSuffix(path, "/attach"):
			attachOutput(t, w, ".\n./file\n"+f.uncopied)
		case strings.HasSuffix(path, "/archive") && r.Method == http.MethodGet:
			stat, _ := json.Marshal(container.PathStat{Name: "volume"})
			w.Header().Set("X-Docker-Container-Path-Stat", base64.StdEncoding.EncodeToString(stat))
			_, _ = w.Write(copyArchive(t))
		case strings.HasSuffix(path, "/archive"):
			_, _ = io.Copy(io.Discard, r.Body)
			if f.onCopy != nil {
				f.onCopy()
			}
		case strings.Contains(path, "/containers/") && r.Method == http.MethodDelete:
			w.WriteHeader(204)
		case strings.Contains(path, "/images/"):
			_, _ = io.WriteString(w, `{"Id":"tools"}`)
		case strings.HasSuffix(path, "/system/df"):
			_, _ = io.WriteString(w, `{"Volumes":[]}`)
		case strings.HasSuffix(path, "/volumes"):
			if f.failVolumes {
				w.WriteHeader(403)
				return
			}
			_, _ = io.WriteString(w, `{"Volumes":[]}`)
		case strings.HasSuffix(path, "/volumes/create"):
			var options client.VolumeCreateOptions
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&options))
			f.volumes[options.Name] = options.Labels
			_ = json.NewEncoder(w).Encode(map[string]any{"Name": options.Name, "Labels": options.Labels})
		case strings.Contains(path, "/volumes/"):
			labels, found := f.volumes[name]
			if !found {
				w.WriteHeader(404)
				_, _ = io.WriteString(w, `{"message":"not found"}`)
				return
			}
			if r.Method == http.MethodDelete {
				delete(f.volumes, name)
				w.WriteHeader(204)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Name": name, "Driver": "local", "Labels": labels})
		default:
			t.Errorf("unexpected Docker request: %s %s", r.Method, path)
			w.WriteHeader(500)
		}
	}
}

func (f *stackRename) names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.volumes))
}

func newStackRename(t *testing.T) *stackRename {
	t.Helper()
	f := &stackRename{dir: t.TempDir(), volumes: map[string]map[string]string{"web_data": {api.ProjectLabel: "web", api.VolumeLabel: "data"}}}
	server := httptest.NewServer(f.serve(t))
	t.Cleanup(server.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(server.URL, "http://"))
	t.Setenv("PROJECTS_DIRECTORY", f.dir)
	var err error
	f.db, err = database.InitializeHub(t.Context(), sqlitestore.URL(filepath.Join(t.TempDir(), "hub.db")), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, f.db.Close()) })
	configured, err := settings.NewSettingsService(t.Context(), f.db)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, configured.Stop(context.WithoutCancel(t.Context()))) })
	require.NoError(t, configured.SetStringSetting(t.Context(), "projectsDirectory", f.dir))
	daemon := docker.NewDockerClientService(t.Context(), nil, nil, nil).WithClient(newVolumeServiceTestDockerClientInternal(t, server))
	events := event.NewEventService(f.db, nil, nil)
	f.kv = kv.NewKVService(f.db)
	f.svc = NewVolumeService(f.db, daemon, events, nil, configured, nil, nil, nil, nil, nil)
	f.projects = project.NewProjectService(f.db, configured, events, nil, daemon, nil, nil, config.Load(), f.kv, nil)
	f.projects.SetStackVolumes(f.svc)

	folder := filepath.Join(f.dir, "web")
	require.NoError(t, os.MkdirAll(folder, 0o755))
	compose := "services:\n  app:\n    image: nginx:alpine\n    volumes:\n      - data:/data\nvolumes:\n  data: {}\n"
	require.NoError(t, os.WriteFile(filepath.Join(folder, "compose.yaml"), []byte(compose), 0o644))
	require.NoError(t, f.db.Create(&project.Project{ID: "stack", Name: "web", DirName: new("web"), Path: folder, Status: project.ProjectStatusStopped}).Error)
	f.addHistory(t, "own", "web_data")
	return f
}

// addHistory stores one policy, one backup and one restore for a volume name.
func (f *stackRename) addHistory(t *testing.T, id, name string) {
	t.Helper()
	at := time.Now().UTC()
	require.NoError(t, f.db.Create(&policies.VolumeBackupPolicy{BaseModel: database.BaseModel{ID: id}, VolumeName: name, Enabled: true, Schedule: "0 0 2 * * *", LocalEnabled: true}).Error)
	require.NoError(t, f.db.Create(&VolumeBackup{BaseModel: database.BaseModel{ID: id}, VolumeName: name, PolicyID: id, Status: VolumeBackupStatusSucceeded}).Error)
	require.NoError(t, f.db.Create(&restore.Run{ID: id, VolumeName: name, NewVolumeName: name, Kind: "full", Mode: "new", Phase: "done", Status: "succeeded", StartedAt: at}).Error)
}

// history lists table:id=volume for policies, backups and both restore columns.
func (f *stackRename) history(t *testing.T) []string {
	t.Helper()
	var rows []string
	for _, query := range []string{
		"SELECT 'policy:' || id || '=' || volume_name FROM volume_backup_policies",
		"SELECT 'backup:' || id || '=' || volume_name FROM volume_backups",
		"SELECT 'restore:' || id || '=' || volume_name || '/' || new_volume_name FROM volume_restore_runs",
	} {
		var part []string
		require.NoError(t, f.db.Raw(query+" ORDER BY id").Scan(&part).Error)
		rows = append(rows, part...)
	}
	return rows
}

func ownHistory(name string) []string {
	return []string{"policy:own=" + name, "backup:own=" + name, "restore:own=" + name + "/" + name}
}

func (f *stackRename) rename(t *testing.T) error {
	t.Helper()
	_, err := f.projects.UpdateProject(t.Context(), "stack", new("app"), nil, nil, nil, user.Actor{})
	return err
}

func (f *stackRename) stackName(t *testing.T) string {
	t.Helper()
	var name string
	require.NoError(t, f.db.Raw("SELECT name FROM projects WHERE id = 'stack'").Scan(&name).Error)
	return name
}

func TestStackRenameMovesSchedulesAndHistory(t *testing.T) {
	f := newStackRename(t)
	locked := map[string]bool{}
	f.onCopy = func() {
		for _, name := range []string{"web_data", "app_data"} {
			unlock, free := f.svc.workspaceLocks.TryLock(name)
			if free {
				unlock()
			}
			locked[name] = !free
		}
	}
	require.NoError(t, f.rename(t))
	require.Equal(t, "app", f.stackName(t))
	require.Equal(t, []string{"app_data"}, f.names())
	require.Equal(t, ownHistory("app_data"), f.history(t))
	require.Equal(t, map[string]bool{"web_data": true, "app_data": true}, locked, "both names are owned during the copy")
	release, err := f.svc.LockForRename([]string{"web_data", "app_data"})
	require.NoError(t, err, "the rename must release its names")
	release()
}

// The advice for a shared name is an own name; the volumes may hold the data of the other stack.
func TestAnOwnNameLeavesTheVolumesOfASharedOne(t *testing.T) {
	f := newStackRename(t)
	folder := filepath.Join(f.dir, "second")
	require.NoError(t, os.MkdirAll(folder, 0o755))
	body := "services:\n  app:\n    image: nginx:alpine\n    volumes:\n      - data:/data\nvolumes:\n  data: {}\n"
	require.NoError(t, os.WriteFile(filepath.Join(folder, "compose.yaml"), []byte("name: web\n"+body), 0o600))
	require.NoError(t, f.db.Create(&project.Project{ID: "second", Name: "second", ComposeProjectName: new("web"), DirName: new("second"), Path: folder, Status: project.ProjectStatusStopped}).Error)
	volumes, history := f.names(), f.history(t)
	// The same when the share of the other stack is not mounted.
	require.NoError(t, os.RemoveAll(filepath.Join(f.dir, "web")))
	_, err := f.projects.UpdateProject(t.Context(), "second", nil, new("name: own\n"+body), nil, nil, user.Actor{})
	require.NoError(t, err)
	require.Equal(t, volumes, f.names())
	require.Equal(t, history, f.history(t))
}

// A volume that was deleted earlier can leave history and a schedule at the new name.
func TestStackRenameKeepsForeignHistoryAndDropsItsSchedule(t *testing.T) {
	f := newStackRename(t)
	f.addHistory(t, "old", "app_data")
	var journal projecttypes.RenameJournal
	f.onCopy = func() {
		raw, _, err := f.kv.Get(t.Context(), projecttypes.RenameJournalKeyPrefix+"stack")
		assert.NoError(t, err)
		assert.NoError(t, json.Unmarshal([]byte(raw), &journal))
	}
	require.NoError(t, f.rename(t))
	require.True(t, journal.MovesBackups)
	require.Equal(t, []string{"old", "old"}, journal.RetainedBackups, "the journal names the foreign rows before the copy")
	require.Equal(t, []string{"policy:own=app_data", "backup:old=app_data", "backup:own=app_data", "restore:old=app_data/app_data", "restore:own=app_data/app_data"}, f.history(t))
}

func TestStackRenameRefusesABusyVolumeBeforeAnyEffect(t *testing.T) {
	for _, name := range []string{"web_data", "app_data", "writer"} {
		t.Run(name, func(t *testing.T) {
			f := newStackRename(t)
			if name == "writer" {
				f.failList = true
				require.NoError(t, f.svc.backup.ReconcileStartup(t.Context(), false))
				f.failList = false
				require.True(t, f.svc.backup.WriterFenced("web_data"))
			} else {
				unlock, free := f.svc.workspaceLocks.TryLock(name)
				require.True(t, free)
				defer unlock()
			}
			var problem *dto.Problem
			require.ErrorAs(t, f.rename(t), &problem)
			require.Equal(t, 409, problem.Status)
			require.Equal(t, "volume.workspace-busy", problem.Code)
			require.Equal(t, "web", f.stackName(t))
			require.Equal(t, []string{"web_data"}, f.names())
			require.Zero(t, f.created)
			require.DirExists(t, filepath.Join(f.dir, "web"))
		})
	}
}

func TestStackRenameKeepsEverythingWhenAFileWasNotCopied(t *testing.T) {
	f := newStackRename(t)
	f.uncopied = "./unreadable\n"
	var problem *dto.Problem
	require.ErrorAs(t, f.rename(t), &problem)
	require.Equal(t, "volume.copy-incomplete", problem.Code)
	require.Equal(t, "web", f.stackName(t))
	require.Equal(t, []string{"web_data"}, f.names(), "the source stays and the incomplete target goes")
	require.Equal(t, ownHistory("web_data"), f.history(t))
	require.DirExists(t, filepath.Join(f.dir, "web"))
}

func TestStackRenameMovesNoHistoryWhenTheStackRowCannotBeSaved(t *testing.T) {
	f := newStackRename(t)
	require.NoError(t, f.db.Exec("CREATE TRIGGER refuse BEFORE UPDATE ON volume_backup_policies BEGIN SELECT RAISE(ABORT, 'refused'); END").Error)
	require.ErrorContains(t, f.rename(t), "refused")
	require.Equal(t, "web", f.stackName(t), "stack and history change together")
	require.Equal(t, ownHistory("web_data"), f.history(t))
	require.Equal(t, []string{"web_data"}, f.names())
}

// interrupted stores the journal of a rename web → app that a crash left at phase.
func (f *stackRename) interrupted(t *testing.T, phase string, change func(*projecttypes.RenameJournal)) {
	t.Helper()
	journal := projecttypes.RenameJournal{
		ProjectID: "stack", OldName: "web", NewName: "app", OldPath: filepath.Join(f.dir, "web"), NewPath: filepath.Join(f.dir, "app"),
		OldDirName: new("web"), NewDirName: "app", Phase: phase, MovesBackups: true,
		Volumes: []volumetypes.JournalVolume{{Key: "data", OldName: "web_data", NewName: "app_data"}},
	}
	if change != nil {
		change(&journal)
	}
	payload, err := json.Marshal(journal)
	require.NoError(t, err)
	require.NoError(t, f.kv.Set(t.Context(), projecttypes.RenameJournalKeyPrefix+"stack", string(payload)))
}

func (f *stackRename) commitRow(t *testing.T) {
	t.Helper()
	require.NoError(t, os.Rename(filepath.Join(f.dir, "web"), filepath.Join(f.dir, "app")))
	require.NoError(t, f.db.Exec("UPDATE projects SET name = 'app', dir_name = 'app', path = ? WHERE id = 'stack'", filepath.Join(f.dir, "app")).Error)
}

func (f *stackRename) recover(t *testing.T) {
	t.Helper()
	require.NoError(t, f.projects.RecoverProjectRenameJournals(t.Context()))
	_, pending, err := f.kv.Get(t.Context(), projecttypes.RenameJournalKeyPrefix+"stack")
	require.NoError(t, err)
	require.False(t, pending)
}

func TestRecoveryCompletesTheHistoryOfACommittedRename(t *testing.T) {
	for _, movesBackups := range []bool{true, false} {
		t.Run(fmt.Sprintf("journal of this version=%t", movesBackups), func(t *testing.T) {
			f := newStackRename(t)
			f.volumes["app_data"] = map[string]string{}
			f.commitRow(t)
			if movesBackups {
				require.NoError(t, f.svc.MoveBackupsInDB(f.db.DB, "web_data", "app_data", nil))
			}
			f.interrupted(t, projecttypes.RenameJournalPhaseTargetsCopied, func(j *projecttypes.RenameJournal) { j.MovesBackups = movesBackups })
			f.recover(t)
			require.Equal(t, []string{"app_data"}, f.names())
			require.Equal(t, ownHistory("app_data"), f.history(t))
		})
	}
}

// The source cleanup stayed pending, and meanwhile a new stack took the old volume name.
func TestRecoveryLeavesTheHistoryOfANewStackAtTheOldName(t *testing.T) {
	f := newStackRename(t)
	f.volumes["app_data"] = map[string]string{}
	f.commitRow(t)
	require.NoError(t, f.svc.MoveBackupsInDB(f.db.DB, "web_data", "app_data", nil))
	f.addHistory(t, "successor", "web_data")
	f.interrupted(t, projecttypes.RenameJournalPhaseSourceCleanupPending, nil)
	f.recover(t)
	require.Equal(t, []string{"policy:own=app_data", "policy:successor=web_data", "backup:own=app_data", "backup:successor=web_data",
		"restore:own=app_data/app_data", "restore:successor=web_data/web_data"}, f.history(t))
}

// The next save finishes a pending rename. It must own the names as the rename itself did.
func TestPendingRenameIsNotRecoveredDuringABackup(t *testing.T) {
	f := newStackRename(t)
	f.volumes["app_data"] = map[string]string{}
	f.commitRow(t)
	f.interrupted(t, projecttypes.RenameJournalPhaseTargetsCopied, func(j *projecttypes.RenameJournal) { j.MovesBackups = false })
	unlock, free := f.svc.workspaceLocks.TryLock("web_data")
	require.True(t, free)
	_, err := f.projects.UpdateProject(t.Context(), "stack", new("other"), nil, nil, nil, user.Actor{})
	var problem *dto.Problem
	require.ErrorAs(t, err, &problem)
	require.Equal(t, []string{"app_data", "web_data"}, f.names())
	require.Equal(t, ownHistory("web_data"), f.history(t))
	unlock()
	_, err = f.projects.UpdateProject(t.Context(), "stack", new("app"), nil, nil, nil, user.Actor{})
	require.NoError(t, err)
	require.Equal(t, []string{"app_data"}, f.names())
}

// lateTarget creates the target after the plan and before the locks, like a restore as new volume.
type lateTarget struct {
	*VolumeService
	create func()
}

func (l lateTarget) LockForRename(names []string) (func(), error) {
	l.create()
	return l.VolumeService.LockForRename(names)
}

func TestStackRenameRefusesATargetCreatedAfterThePlan(t *testing.T) {
	f := newStackRename(t)
	f.projects.SetStackVolumes(lateTarget{f.svc, func() { f.volumes["app_data"] = map[string]string{"owner": "other"} }})
	var conflict *volumetypes.ProjectVolumeRenameConflictError
	require.ErrorAs(t, f.rename(t), &conflict)
	require.Equal(t, []string{"app_data", "web_data"}, f.names(), "the foreign volume stays")
	release, err := f.svc.LockForRename([]string{"web_data"})
	require.NoError(t, err)
	release()
}

// The folder already had the new name, so the path of an uncommitted rename equals the target path.
func TestRecoveryKeepsTheSourceWhenOnlyTheFolderHasTheNewName(t *testing.T) {
	f := newStackRename(t)
	folder := filepath.Join(f.dir, "app")
	require.NoError(t, os.Rename(filepath.Join(f.dir, "web"), folder))
	require.NoError(t, f.db.Exec("UPDATE projects SET dir_name = 'app', path = ? WHERE id = 'stack'", folder).Error)
	f.volumes["app_data"] = map[string]string{}
	f.interrupted(t, projecttypes.RenameJournalPhaseTargetsCopied, func(j *projecttypes.RenameJournal) {
		j.OldPath, j.OldDirName = folder, new("app")
	})
	f.recover(t)
	require.Equal(t, []string{"web_data"}, f.names())
	require.Equal(t, "web", f.stackName(t))
	require.Equal(t, ownHistory("web_data"), f.history(t))
	require.DirExists(t, folder)
}

// The committed target volume vanished while the source still exists, so recovery goes back.
func TestRecoveryReturnsOnlyTheMovedHistory(t *testing.T) {
	for _, movesBackups := range []bool{true, false} {
		t.Run(fmt.Sprintf("journal of this version=%t", movesBackups), func(t *testing.T) {
			f := newStackRename(t)
			f.addHistory(t, "old", "app_data")
			require.NoError(t, f.db.Exec("DELETE FROM volume_backup_policies WHERE id = 'old'").Error)
			f.commitRow(t)
			if movesBackups {
				require.NoError(t, f.svc.MoveBackupsInDB(f.db.DB, "web_data", "app_data", nil))
			}
			f.interrupted(t, projecttypes.RenameJournalPhaseSourceCleanupPending, func(j *projecttypes.RenameJournal) {
				if j.MovesBackups = movesBackups; movesBackups {
					j.RetainedBackups = []string{"old"}
				}
			})
			f.recover(t)
			require.Equal(t, "web", f.stackName(t))
			require.Equal(t, []string{"web_data"}, f.names())
			require.Equal(t, []string{"policy:own=web_data", "backup:old=app_data", "backup:own=web_data", "restore:old=app_data/app_data", "restore:own=web_data/web_data"}, f.history(t))
		})
	}
}

func TestMovedScheduleNeverReplacesAnExistingOne(t *testing.T) {
	f := newStackRename(t)
	f.addHistory(t, "other", "app_data")
	for range 2 {
		require.NoError(t, f.svc.MoveBackupsInDB(f.db.DB, "web_data", "app_data", nil))
		require.Equal(t, []string{"policy:other=app_data", "policy:own=web_data"}, f.history(t)[:2])
	}
}

func TestVolumeRenameNeedsACompleteCopyDirectAndEdge(t *testing.T) {
	for _, transport := range []string{"direct", "edge"} {
		t.Run(transport, func(t *testing.T) {
			f := &helperLifecycleFixture{uncopied: "./unreadable\n"}
			call := pruneTransport(t, transport, pruneRouter(t, f.service(t)))
			status, body := call("POST", "/api/environments/0/volumes/data/rename", "", []byte(`{"name":"renamed"}`))
			require.Equal(t, 409, status, string(body))
			require.Contains(t, string(body), "volume.copy-incomplete")
			require.NotContains(t, string(body), "unreadable", "file names go to the log only")
			require.Equal(t, []string{"renamed"}, f.removed, "only the incomplete target is removed")
		})
	}
}

func TestRunsWaitForARenameAndForTheWriterSearch(t *testing.T) {
	f := newStackRename(t)
	admitted := map[string]bool{}
	f.onCopy = func() {
		for _, name := range []string{"web_data", "app_data"} {
			release, ok := f.svc.HoldForRun([]string{name})
			if admitted[name] = ok; ok {
				release()
			}
		}
	}
	running, ok := f.svc.HoldForRun([]string{"web_data"})
	require.True(t, ok)
	require.Error(t, f.rename(t), "a run uses the volume")
	running()
	require.NoError(t, f.rename(t))
	require.Equal(t, map[string]bool{"web_data": false, "app_data": false}, admitted, "a run during the copy would write into the volume that is removed afterwards")
	release, ok := f.svc.HoldForRun([]string{"web_data", "app_data"})
	require.True(t, ok, "the rename must release its claims")
	release()

	// Docker does not answer yet: a container of the killed hub may still write to any volume.
	f = newStackRename(t)
	f.failList = true
	require.NoError(t, f.svc.backup.ReconcileStartup(t.Context(), false))
	_, ok = f.svc.HoldForRun([]string{"web_data"})
	require.False(t, ok)
	release, ok = f.svc.HoldForRun(nil)
	require.True(t, ok, "a run without volumes does not wait")
	release()
	f.failList, f.failVolumes = false, true
	require.Error(t, f.svc.backup.ReconcileStartup(t.Context(), false))
	release, ok = f.svc.HoldForRun([]string{"web_data"})
	require.True(t, ok)
	release()
}
