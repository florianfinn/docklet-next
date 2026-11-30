// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original attribution refusal and recorded-file mode regression coverage.

package project

import (
	"context"
	"encoding/json"
	"errors"
	updatertypes "go.getarcane.app/updater/types"
	"os"
	"path/filepath"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const attributionCode = "compose.env-attribution-unavailable"

func failingAttribution(ctx context.Context) context.Context {
	return projects.WithComposeContainerLabels(ctx, func(context.Context) ([]map[string]string, error) { return nil, errors.New("raw-docker-sentinel") })
}
func TestAttributionFailureRefusesBeforeEffects(t *testing.T) {
	for _, operation := range []string{"deploy", "redeploy", "services", "prepare", "execute", "persisted-execute", "deploy-lifecycle"} {
		t.Run(operation, func(t *testing.T) {
			f := newLifecycleFixture(t)
			ctx := t.Context()
			_, _, snapshot, intent := recordedLifecycle(t, f)
			if operation == "persisted-execute" {
				body, e := json.Marshal(intent)
				require.NoError(t, e)
				intent = &dto.LifecycleIntent{}
				require.NoError(t, json.Unmarshal(body, intent))
			}
			var before Project
			require.NoError(t, f.db.First(&before, "id = ?", f.project.ID).Error)
			points := len(lifecyclePoints(t, f))
			tags := f.tagWrites
			ctx = failingAttribution(ctx)
			actor := user.Actor{ID: "operator"}
			var err error
			switch operation {
			case "deploy":
				err = f.service.DeployProject(ctx, f.project.ID, actor, nil)
			case "redeploy":
				err = f.service.RedeployProject(ctx, f.project.ID, actor, nil)
			case "services":
				err = f.service.UpdateProjectServices(ctx, f.project.ID, []string{"app"}, actor, false)
			case "prepare":
				var prepared *dto.LifecycleIntent
				prepared, err = f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, dto.LifecycleRequest{})
				require.Nil(t, prepared)
			case "execute", "persisted-execute":
				var result *dto.LifecycleResult
				result, err = f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, actor)
				require.Equal(t, attributionCode, result.Code)
				require.Equal(t, 503, result.HTTPStatus)
			case "deploy-lifecycle":
				err = f.service.deployLifecycle(ctx, snapshot, false, nil)
			}
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.Equal(t, attributionCode, problem.Problem.Code)
			require.Equal(t, 503, problem.Status)
			require.NotContains(t, err.Error(), "raw-docker-sentinel")
			require.Zero(t, f.deploys)
			require.Zero(t, f.pulls)
			require.Equal(t, tags, f.tagWrites)
			require.Len(t, lifecyclePoints(t, f), points)
			var after Project
			require.NoError(t, f.db.First(&after, "id = ?", f.project.ID).Error)
			require.Equal(t, before.Status, after.Status)
			require.Equal(t, lifecycleOriginal, lifecycleFile(t, f, "compose.yaml"))
		})
	}
}
func TestRecordedRecoveryPreservesLiveMode(t *testing.T) {
	for _, existing := range []bool{true, false} {
		t.Run(map[bool]string{true: "existing", false: "new"}[existing], func(t *testing.T) {
			f := newLifecycleFixture(t)
			_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
			require.NoError(t, err)
			desired := *current
			desired.Files = append([]life.File{}, current.Files...)
			path := filepath.Join(f.project.Path, "recovered.env")
			if existing {
				require.NoError(t, os.WriteFile(path, []byte("old"), 0660))
				require.NoError(t, os.Chmod(path, 0660))
			}
			// Capture the actual source before adding the desired recovery file.
			_, current, err = f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
			require.NoError(t, err)
			desired.Files = append(desired.Files, life.File{Path: "recovered.env", Present: true, Content: []byte("new")})
			err = f.service.lifecycleWrite(t.Context(), f.project, current, &desired, user.Actor{ID: "operator"})
			require.NoError(t, err)
			info, err := os.Stat(path)
			require.NoError(t, err)
			mode := os.FileMode(0600)
			if existing {
				mode = 0660
			}
			require.Equal(t, mode, info.Mode().Perm())
		})
	}
}

func TestAttributionReadAndRestartFallback(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := failingAttribution(t.Context())
	model, _, err := f.service.loadComposeProjectForProject(ctx, f.project, nil)
	require.NoError(t, err)
	require.NotNil(t, model)
	// No Docker daemon in tests: reaching the Compose restart, not the
	// attribution refusal, proves that restart keeps the fallback.
	t.Setenv("DOCKER_HOST", "unix://"+filepath.Join(t.TempDir(), "absent.sock"))
	err = f.service.RestartProject(ctx, f.project.ID, nil, user.Actor{ID: "operator"})
	require.ErrorContains(t, err, "failed to restart project")
	var problem *imageDTO.OperationError
	require.False(t, errors.As(err, &problem) && problem.Problem.Code == attributionCode, "restart must not refuse on a listing failure")
}

func TestRecordedRecoveryRejectsSymlinkAndStatError(t *testing.T) {
	for _, kind := range []string{"symlink", "stat-error"} {
		t.Run(kind, func(t *testing.T) {
			f := newLifecycleFixture(t)
			_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
			require.NoError(t, err)
			desired := *current
			path := "recover.env"
			if kind == "symlink" {
				require.NoError(t, os.Symlink("service.env", filepath.Join(f.project.Path, path)))
			} else {
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "parent"), []byte("sentinel"), 0600))
				path = "parent/recover.env"
			}
			desired.Files = []life.File{{Path: path, Present: true, Content: []byte("replacement")}}
			err = f.service.lifecycleWrite(t.Context(), f.project, current, &desired, user.Actor{ID: "operator"})
			require.Error(t, err)
			require.Equal(t, "SYNTHETIC_VALUE=original\n", lifecycleFile(t, f, "service.env"))
		})
	}
}

func TestAttributionRecoveryRefusesBeforeRewrite(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx, _, snapshot, _ := recordedLifecycle(t, f)
	run := uuid.NewString()
	snapshot.RunID = run
	point, err := f.service.lifecycleStore().Prepare(ctx, snapshot, run, "", "settled")
	require.NoError(t, err)
	require.NoError(t, f.service.lifecyclePinPoint(ctx, point, snapshot))
	result := &dto.LifecycleResult{RunID: run, RestorePointID: point.ID}
	tags := f.tagWrites
	require.NoError(t, f.service.recoverOwnPoint(failingAttribution(t.Context()), run, f.registration, &lifecycleExecution{point: point}, snapshot, user.Actor{ID: "operator"}, result))
	require.NotNil(t, result.Recovery)
	require.Equal(t, attributionCode, result.Recovery.Code)
	require.Zero(t, f.deploys)
	require.Equal(t, tags, f.tagWrites)
	require.Equal(t, lifecycleOriginal, lifecycleFile(t, f, "compose.yaml"))
}

func TestAttributionWorkspaceCallerPreservesProblem(t *testing.T) {
	f := newLifecycleFixture(t)
	err := f.service.UpdateProjectServiceImages(failingAttribution(t.Context()), f.project.ID, map[string]updatertypes.ServiceImageChange{"app": {ExpectedRef: "registry.example.com/app:1.0.0", TargetRef: "registry.example.com/app:1.1.0"}}, user.Actor{ID: "operator"})
	var problem *imageDTO.OperationError
	require.ErrorAs(t, err, &problem)
	require.Equal(t, attributionCode, problem.Problem.Code)
	require.Zero(t, f.deploys)
	require.Zero(t, f.pulls)
}

// An attribution refusal precedes the deploy point: no lease is kept, and no
// run row, restore point, retention pin or point evidence survives the refusal.
func TestAttributionRefusalPrecedesDeployPoint(t *testing.T) {
	for _, op := range []activity.RuntimeOperation{activity.RuntimeDeployProject, activity.RuntimeRedeployProject} {
		t.Run(string(op), func(t *testing.T) {
			f := newLifecycleFixture(t)
			f.establishBaseline()
			tags := f.tagWrites
			f.mu.Lock()
			f.listFails = true
			f.mu.Unlock()
			out := runDeployPoint(t, f, op)
			require.Equal(t, activityDTO.StatusFailed, out.Status)
			require.NotNil(t, out.ImageLifecycle)
			require.Equal(t, attributionCode, out.ImageLifecycle.Code)
			require.Empty(t, out.ImageLifecycle.RestorePointID)
			require.Empty(t, out.ImageLifecycle.PointCode)
			require.Empty(t, lifecyclePoints(t, f))
			var runs int64
			require.NoError(t, f.db.Model(&life.Run{}).Where("id = ?", out.ID).Count(&runs).Error)
			require.Zero(t, runs)
			f.mu.Lock()
			require.Equal(t, tags, f.tagWrites)
			require.Zero(t, f.deploys)
			f.mu.Unlock()
			release, err := f.service.imageService.ImageGuard().Acquire(t.Context())
			require.NoError(t, err, "image lease must be free after the refusal")
			release()
		})
	}
}
