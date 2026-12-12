// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original regressions for hash-only inputs beside the stack directory inside the projects directory; review R1 fixes; R9 regressions. M60 #841: stable version defaults, explicit automatic version eligibility and regression evidence.

package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/loader"
	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/activity"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// besideCompose reads service.env from the stack and shared.env from the directory above it.
var besideCompose = strings.Replace(lifecycleOriginal, "    env_file: service.env\n", "    env_file:\n      - service.env\n      - ../shared.env\n", 1)

func besideLifecycle(t *testing.T, f *lifecycleFixture) (context.Context, string, *life.Snapshot, *dto.LifecycleIntent) {
	t.Helper()
	path := filepath.Join(f.root, "shared.env")
	require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=original\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(besideCompose), 0600))
	ctx := t.Context()
	_, snapshot, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	snapshot.RunID = uuid.NewString()
	require.NoError(t, f.service.lifecycleStore().SaveBaseline(ctx, snapshot))
	_, revision, err := f.service.lifecycleStore().Baseline(ctx, snapshot)
	require.NoError(t, err)
	intent := &dto.LifecycleIntent{Request: dto.LifecycleRequest{ExpectedRevision: snapshot.SavedRevision}, TargetIdentity: snapshot.TargetIdentity, SavedRevision: snapshot.SavedRevision, ObservedRevision: lifecycleObserved(snapshot), BaselineRevision: revision, Selections: []dto.ImageSelection{{Service: "app", SourceReference: "registry.example.com/app:1.0.0", Reference: "registry.example.com/app:1.1.0", Digest: lifecycleDigest, ImageID: lifecycleNewID, Platform: "linux/amd64", Kind: "version"}}}
	return ctx, path, snapshot, intent
}

// A file beside the stack inside the projects directory is an input by hash:
// eligible, bound into the revision, never part of the writable files.
func TestBesideStackInputIsHashOnlyAndEligible(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx, path, snapshot, _ := besideLifecycle(t, f)
	require.Len(t, snapshot.Outside, 1)
	require.Equal(t, path, snapshot.Outside[0].Path)
	require.Empty(t, snapshot.External)
	require.Equal(t, life.Hash([]any{snapshot.Files, snapshot.Model, snapshot.External, snapshot.Outside}), snapshot.SavedRevision)
	for _, file := range snapshot.Files {
		require.False(t, strings.Contains(file.Path, "shared.env"), "beside-stack file %s entered the writable set", file.Path)
	}
	eligibility, err := f.service.ImageUpdateEligibility(ctx, f.project.ID)
	require.NoError(t, err)
	require.Nil(t, eligibility.Project)
	require.Equal(t, []dto.ServiceEligibility{{Service: "app", Eligible: true, Strategy: "tag", PolicySource: "default"}}, eligibility.Services)

	require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=changed\n"), 0600))
	_, current, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	require.NotEqual(t, snapshot.SavedRevision, current.SavedRevision)
	status, err := f.service.ImageBaselineStatus(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	require.False(t, status.Available)
	require.Equal(t, "update.config-drift", status.Code)
}

// Update and restore succeed and leave the beside-stack file untouched.
func TestBesideStackUpdateAndRestoreNeverWriteIt(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx, path, snapshot, intent := besideLifecycle(t, f)
	writes := recordedWriteCounter(t, path)
	result, err := f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator"})
	require.NoError(t, err)
	require.True(t, result.Verified)
	require.Contains(t, lifecycleFile(t, f, "compose.yaml"), "registry.example.com/app:1.1.0")
	point := lifecyclePoints(t, f)[0]
	_, current, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	restore, err := f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, dto.LifecycleRequest{PointID: point.ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	result, err = f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, restore, user.Actor{ID: "operator"})
	require.NoError(t, err)
	require.True(t, result.Verified)
	require.Zero(t, *writes)
	require.Equal(t, "SHARED_VALUE=original\n", readRecordedLifecycleFile(t, path))
	require.Equal(t, snapshot.Outside, current.Outside)
	require.Equal(t, besideCompose, lifecycleFile(t, f, "compose.yaml"))
}

// A changed beside-stack file stops every effect phase with zero effects: it
// cannot be restored, so no update, write, restart, restore or recovery may proceed.
func TestBesideStackChangeStopsEffects(t *testing.T) {
	for _, phase := range []string{"admission-effect", "write", "restart", "restore", "recovery"} {
		t.Run(phase, func(t *testing.T) {
			f := newLifecycleFixture(t)
			ctx, path, snapshot, intent := besideLifecycle(t, f)
			writes := recordedWriteCounter(t, path)
			change := func() { require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=changed\n"), 0600)) }
			switch phase {
			case "admission-effect":
				change()
				_, err := f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator"})
				lifecycleCode(t, err, "update.target-changed")
			case "write":
				desired, err := lifecycleVersionFiles(snapshot, intent.Selections)
				require.NoError(t, err)
				change()
				err = f.service.lifecycleWrite(ctx, f.project, snapshot, desired, user.Actor{ID: "operator"})
				lifecycleCode(t, err, "update.target-changed")
			case "restart":
				change()
				err := f.service.deployLifecycle(ctx, snapshot, false, snapshot)
				lifecycleCode(t, err, "update.target-changed")
			case "restore":
				point, err := f.service.lifecycleStore().Prepare(ctx, snapshot, uuid.NewString(), "", "settled")
				require.NoError(t, err)
				require.NoError(t, f.service.lifecyclePinPoint(ctx, point, snapshot))
				change()
				_, current, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
				require.NoError(t, err)
				_, err = f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, dto.LifecycleRequest{PointID: point.ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
				lifecycleCode(t, err, "update.target-changed")
			case "recovery":
				run := uuid.NewString()
				snapshot.RunID = run
				point, err := f.service.lifecycleStore().Prepare(ctx, snapshot, run, "", "settled")
				require.NoError(t, err)
				require.NoError(t, f.service.lifecyclePinPoint(ctx, point, snapshot))
				result := &dto.LifecycleResult{RunID: run, RestorePointID: point.ID}
				point.Available = true
				change()
				err = f.service.recoverOwnPoint(ctx, run, f.registration, &lifecycleExecution{point: point}, snapshot, user.Actor{ID: "operator"}, result)
				require.NoError(t, err)
				require.NotNil(t, result.Recovery)
				require.Equal(t, "update.target-changed", result.Recovery.Code)
			}
			require.Zero(t, *writes)
			require.Equal(t, "SHARED_VALUE=changed\n", readRecordedLifecycleFile(t, path))
			require.Equal(t, besideCompose, lifecycleFile(t, f, "compose.yaml"))
			require.Zero(t, f.deploys)
			require.Zero(t, f.pulls)
			require.Equal(t, lifecycleOldID, f.tags["registry.example.com/app:1.0.0"])
		})
	}
}

// Inside the projects directory by path but outside it by symlink target stays refused.
func TestBesideStackSymlinkOutOfRootRefuses(t *testing.T) {
	f := newLifecycleFixture(t)
	target := filepath.Join(t.TempDir(), "elsewhere.env")
	require.NoError(t, os.WriteFile(target, []byte("SHARED_VALUE=elsewhere\n"), 0600))
	require.NoError(t, os.Symlink(target, filepath.Join(f.root, "shared.env")))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(besideCompose), 0600))
	_, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.Error(t, err)
	eligibility, err := f.service.ImageUpdateEligibility(t.Context(), f.project.ID)
	if err == nil {
		require.False(t, eligibility.Project == nil && len(eligibility.Services) == 1 && eligibility.Services[0].Eligible, "a symlink out of the projects directory must not be eligible")
	}
}

// Review R1-04: a failed restore whose point reads other beside-stack files than
// the pre-attempt configuration still recovers while every file is unchanged.
func TestBesideStackRecoveryAcrossDifferentInputs(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx, _, saved, _ := besideLifecycle(t, f)
	run := uuid.NewString()
	saved.RunID = run
	point, err := f.service.lifecycleStore().Prepare(ctx, saved, run, "", "settled")
	require.NoError(t, err)
	require.NoError(t, f.service.lifecyclePinPoint(ctx, point, saved))
	// The attempt wrote a configuration that reads another beside-stack file.
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "other.env"), []byte("SHARED_VALUE=other\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "../shared.env", "../other.env", 1)), 0600))
	_, intended, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	require.NotEqual(t, saved.Outside, intended.Outside)
	result := &dto.LifecycleResult{RunID: run, RestorePointID: point.ID}
	point.Available = true
	require.NoError(t, f.service.recoverOwnPoint(ctx, run, f.registration, &lifecycleExecution{point: point}, intended, user.Actor{ID: "operator"}, result))
	require.NotNil(t, result.Recovery)
	require.NotEqual(t, "unavailable", result.Recovery.Outcome, "recovery refused with %s", result.Recovery.Code)
	require.Equal(t, besideCompose, lifecycleFile(t, f, "compose.yaml"))
}

// Review R1-06: a beside-stack file is read only up to the capture budget.
func TestBesideStackOversizeInputRefuses(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE="+strings.Repeat("a", lifecycleInputBudget)+"\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(besideCompose), 0600))
	_, err := f.service.lifecycleInputs(t.Context(), f.project)
	lifecycleCode(t, err, "update.snapshot-unavailable")
	_, _, err = lifecycleOutsideInput(t.Context(), f.root, filepath.Join(f.root, "shared.env"), lifecycleInputBudget)
	lifecycleCode(t, err, "update.snapshot-unavailable")
}

// Review R1-07: switching env files between the two loads cannot pair the new
// Compose bytes with the old file's hash, even when the environment is equal.
func TestBesideStackEnvFileSwitchBetweenLoadsRefuses(t *testing.T) {
	f := newLifecycleFixture(t)
	for _, name := range []string{"shared.env", "other.env"} {
		require.NoError(t, os.WriteFile(filepath.Join(f.root, name), []byte("SHARED_VALUE=same\n"), 0600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(besideCompose), 0600))
	original := lifecycleLoadCompose
	t.Cleanup(func() { lifecycleLoadCompose = original })
	loads := 0
	lifecycleLoadCompose = func(ctx context.Context, composeFile, projectName, projectsDirectory string, autoInjectEnv bool, pathMapper *projects.PathMapper, envOverride projects.EnvMap, configureLoader func(*loader.Options), lenient bool, dependencies *projectDTO.ComposeDependencies, services []string, prepare projects.PrepareProjectFunc) (*compose.Project, error) {
		model, err := original(ctx, composeFile, projectName, projectsDirectory, autoInjectEnv, pathMapper, envOverride, configureLoader, lenient, dependencies, services, prepare)
		if loads++; loads == 1 {
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "../shared.env", "../other.env", 1)), 0600))
		}
		return model, err
	}
	_, err := f.service.lifecycleInputs(t.Context(), f.project)
	lifecycleCode(t, err, "update.target-changed")
}

// Review R3-02: beside-stack files share one capture budget.
func TestBesideStackAggregateBudget(t *testing.T) {
	f := newLifecycleFixture(t)
	half := []byte("SHARED_VALUE=" + strings.Repeat("a", lifecycleInputBudget*3/4) + "\n")
	for _, name := range []string{"shared.env", "other.env"} {
		require.NoError(t, os.WriteFile(filepath.Join(f.root, name), half, 0600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "      - ../shared.env\n", "      - ../shared.env\n      - ../other.env\n", 1)), 0600))
	_, err := f.service.lifecycleInputs(t.Context(), f.project)
	lifecycleCode(t, err, "update.snapshot-unavailable")
}

// Only env files may sit beside the stack: a beside config, secret or label file
// refuses, also when an env file names the same path.
func TestBesideStackOnlyEnvFiles(t *testing.T) {
	for name, tc := range map[string]struct{ compose, want string }{
		"config":           {compose: withServiceKey("configs: [app_config]") + "configs:\n  app_config:\n    file: ../shared.env\n", want: "../shared.env"},
		"secret":           {compose: withServiceKey("secrets: [app_secret]") + "secrets:\n  app_secret:\n    file: ../shared.env\n", want: "../shared.env"},
		"label file":       {compose: strings.Replace(lifecycleOriginal, "    env_file:", "    label_file: ../shared.env\n    env_file:", 1)},
		"label = env file": {compose: strings.Replace(besideCompose, "    env_file:", "    label_file: ../shared.env\n    env_file:", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=original\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(tc.compose), 0600))
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
			require.Equal(t, imageDTO.Binding{Scope: "project", Reason: "outside-project", Path: tc.want}, *problem.Problem.Binding)
		})
	}
}

// Review R5-01: a config or secret whose interpolated path resolves to an
// admitted beside-stack env file still refuses.
func TestBesideStackResolvedResourceRefuses(t *testing.T) {
	for _, kind := range []string{"configs", "secrets"} {
		t.Run(kind, func(t *testing.T) {
			f := newLifecycleFixture(t)
			require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=original\n"), 0600))
			compose := strings.Replace(besideCompose, "    env_file:", "    "+kind+": [app_file]\n    env_file:", 1) + kind + ":\n  app_file:\n    file: ${SHARED_FILE:-../shared.env}\n"
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(compose), 0600))
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
			require.Equal(t, "outside-project", problem.Problem.Binding.Reason)
		})
	}
}

// Review R5-02: a restore whose source alone reads a beside-stack env file stops
// before retagging when that file changes after the run pin.
func TestBesideStackRestoreTagChecksSource(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := t.Context()
	// The point: the original configuration without a beside-stack file.
	_, saved, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	point, err := f.service.lifecycleStore().Prepare(ctx, saved, uuid.NewString(), "", "settled")
	require.NoError(t, err)
	require.NoError(t, f.service.lifecyclePinPoint(ctx, point, saved))
	// The current source reads ../shared.env, and the tag has moved on.
	path := filepath.Join(f.root, "shared.env")
	require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=original\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(besideCompose), 0600))
	f.mu.Lock()
	f.tags["registry.example.com/app:1.0.0"] = lifecycleNewID
	f.mu.Unlock()
	_, current, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	require.Len(t, current.Outside, 1)
	restore, err := f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, dto.LifecycleRequest{PointID: point.ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	changed := false
	f.onInspect = func(ref string) {
		// The inspect of the target reference right after the run pin tag.
		f.mu.Lock()
		pinned := false
		for tag := range f.tags {
			pinned = pinned || strings.HasSuffix(tag, ":frozen")
		}
		f.mu.Unlock()
		if pinned && ref == "registry.example.com/app:1.0.0" && !changed {
			changed = true
			require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=changed\n"), 0600))
		}
	}
	_, err = f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, restore, user.Actor{ID: "operator"})
	require.True(t, changed, "the source file must change after the run pin")
	lifecycleCode(t, err, "update.target-changed")
	f.mu.Lock()
	defer f.mu.Unlock()
	require.Equal(t, lifecycleNewID, f.tags["registry.example.com/app:1.0.0"], "restore retagged after the source changed")
}

// Review R5-03: an optional beside-stack env file may be absent; its later
// appearance reads as a change.
func TestBesideStackOptionalEnvFileAbsent(t *testing.T) {
	f := newLifecycleFixture(t)
	compose := strings.Replace(besideCompose, "      - ../shared.env\n", "      - path: ../shared.env\n        required: false\n", 1)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(compose), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	require.Equal(t, []life.ExternalInput{{Path: filepath.Join(f.root, "shared.env")}}, snapshot.Outside)
	require.NoError(t, f.service.checkLifecycleExternal(t.Context(), snapshot))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=new\n"), 0600))
	lifecycleCode(t, f.service.checkLifecycleExternal(t.Context(), snapshot), "update.target-changed")
}

// Review R6-01: an absolute link resolves for Compose to a host path; capture
// reads that same file, so a link out of the projects directory refuses even when
// a look-alike exists under the root, or nothing does.
func TestBesideStackAbsoluteLinkReadsComposeTarget(t *testing.T) {
	for _, lookalike := range []bool{true, false} {
		t.Run(map[bool]string{true: "look-alike under root", false: "nothing under root"}[lookalike], func(t *testing.T) {
			f := newLifecycleFixture(t)
			target := filepath.Join(t.TempDir(), "elsewhere.env")
			require.NoError(t, os.WriteFile(target, []byte("SHARED_VALUE=elsewhere\n"), 0600))
			if lookalike {
				mirror := filepath.Join(f.root, target)
				require.NoError(t, os.MkdirAll(filepath.Dir(mirror), 0700))
				require.NoError(t, os.WriteFile(mirror, []byte("SHARED_VALUE=lookalike\n"), 0600))
			}
			require.NoError(t, os.Symlink(target, filepath.Join(f.root, "shared.env")))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(besideCompose), 0600))
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
			require.Equal(t, "outside-project", problem.Problem.Binding.Reason)
		})
	}
}

// Review R7: any env file Compose reads beside the stack qualifies once it
// resolves inside the projects directory, also through interpolation.
func TestBesideStackInterpolatedEnvFileCaptured(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=original\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "../shared.env", "${SHARED_ENV:-../shared.env}", 1)), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	require.Len(t, snapshot.Outside, 1)
}

// Review R7-02: an absolute path whose link leads out of the projects directory
// refuses, even when the lexically cleaned path names a file inside it.
func TestBesideStackLinkThenParentRefuses(t *testing.T) {
	f := newLifecycleFixture(t)
	elsewhere := filepath.Join(t.TempDir(), "outer", "inner")
	require.NoError(t, os.MkdirAll(elsewhere, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(elsewhere), "shared.env"), []byte("SHARED_VALUE=elsewhere\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=inside\n"), 0600))
	require.NoError(t, os.Symlink(elsewhere, filepath.Join(f.root, "link")))
	path := f.root + "/link/../shared.env"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "../shared.env", path, 1)), 0600))
	_, err := f.service.lifecycleInputs(t.Context(), f.project)
	var problem *imageDTO.OperationError
	require.ErrorAs(t, err, &problem)
	require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
	require.Equal(t, "outside-project", problem.Problem.Binding.Reason)
}

// Review R7-03: with the projects directory configured through a link, a beside
// env file named by the resolved path is captured.
func TestBesideStackLinkedProjectsRoot(t *testing.T) {
	f := newLifecycleFixture(t)
	linked := filepath.Join(t.TempDir(), "projects")
	require.NoError(t, os.Symlink(f.root, linked))
	require.NoError(t, f.service.settingsService.SetStringSetting(t.Context(), "projectsDirectory", linked))
	f.project.Path = filepath.Join(linked, "example-stack")
	require.NoError(t, f.db.Save(f.project).Error)
	real, err := filepath.EvalSymlinks(f.root)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=original\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "example-stack", "compose.yaml"), []byte(strings.Replace(besideCompose, "../shared.env", filepath.Join(real, "shared.env"), 1)), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	require.Len(t, snapshot.Outside, 1)
}

// Review R8-01: a path that lexically names the stack but resolves outside it
// (link, then parent) is hash-only and its changes are seen.
func TestBesideStackLexicallyInsideResolvedOutside(t *testing.T) {
	f := newLifecycleFixture(t)
	neighbour := filepath.Join(f.root, "neighbour", "sub")
	require.NoError(t, os.MkdirAll(neighbour, 0700))
	shared := filepath.Join(f.root, "neighbour", "shared.env")
	require.NoError(t, os.WriteFile(shared, []byte("SHARED_VALUE=neighbour\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "shared.env"), []byte("SHARED_VALUE=stack\n"), 0600))
	require.NoError(t, os.Symlink(neighbour, filepath.Join(f.project.Path, "link")))
	path := f.project.Path + "/link/../shared.env"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "../shared.env", path, 1)), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	require.Len(t, snapshot.Outside, 1)
	require.NoError(t, os.WriteFile(shared, []byte("SHARED_VALUE=changed\n"), 0600))
	lifecycleCode(t, f.service.checkLifecycleExternal(t.Context(), snapshot), "update.target-changed")
}

// Review R8-02: a literal path through another link alias of the projects
// directory is decided by its resolved location, like an interpolated one.
func TestBesideStackProjectsAliasLiteralPath(t *testing.T) {
	f := newLifecycleFixture(t)
	alias := filepath.Join(t.TempDir(), "alias")
	require.NoError(t, os.Symlink(f.root, alias))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=original\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "../shared.env", filepath.Join(alias, "shared.env"), 1)), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	require.Len(t, snapshot.Outside, 1)
}

// Review R8-03: the point retention tags before a restore recheck the desired
// snapshot's beside-stack files too, before every tag.
func TestBesideStackRestorePointTagsCheckDesired(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := t.Context()
	worker := "  worker:\n    image: registry.example.com/worker:1.0.0\n"
	f.mu.Lock()
	f.tags["registry.example.com/worker:1.0.0"] = lifecycleOldID
	f.workloads["worker"] = lifecycleWorkload{ID: strings.Repeat("e", 64), Service: "worker", Project: "example-stack", Reference: "registry.example.com/worker:1.0.0", ImageID: lifecycleOldID, Running: true}
	f.mu.Unlock()
	path := filepath.Join(f.root, "shared.env")
	require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=original\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(besideCompose+worker), 0600))
	_, pointSnapshot, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	require.Len(t, pointSnapshot.Outside, 1)
	point, err := f.service.lifecycleStore().Prepare(ctx, pointSnapshot, uuid.NewString(), "", "settled")
	require.NoError(t, err)
	require.NoError(t, f.service.lifecyclePinPoint(ctx, point, pointSnapshot))
	// The current source reads no beside file; the point to restore does.
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(lifecycleOriginal+worker), 0600))
	_, current, err := f.service.lifecycleCurrent(ctx, f.project.ID, f.registration)
	require.NoError(t, err)
	require.Empty(t, current.Outside)
	restore, err := f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, dto.LifecycleRequest{PointID: point.ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	// Change the desired-only file on the first retention tag of the new point.
	tags := 0
	f.onTag = func(string) error {
		if tags++; tags == 1 {
			require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=changed\n"), 0600))
		}
		return nil
	}
	_, err = f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, restore, user.Actor{ID: "operator"})
	lifecycleCode(t, err, "update.target-changed")
	require.Equal(t, 1, tags, "a further tag was written after the desired file changed")
}

// Review R9-03: own-point recovery never saves a beside-stack file edited during
// its deploy as the baseline of the deployed model.
func TestBesideStackRecoveryBaselineRefusesEditDuringDeploy(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx, path, saved, _ := besideLifecycle(t, f)
	run := uuid.NewString()
	saved.RunID = run
	point, err := f.service.lifecycleStore().Prepare(ctx, saved, run, "", "settled")
	require.NoError(t, err)
	require.NoError(t, f.service.lifecyclePinPoint(ctx, point, saved))
	point.Available = true
	f.up = func(context.Context, *compose.Project) error {
		return os.WriteFile(path, []byte("SHARED_VALUE=changed\n"), 0600)
	}
	result := &dto.LifecycleResult{RunID: run, RestorePointID: point.ID}
	require.NoError(t, f.service.recoverOwnPoint(ctx, run, f.registration, &lifecycleExecution{point: point, enteredDeploy: true}, saved, user.Actor{ID: "operator"}, result))
	require.Equal(t, 1, f.deploys)
	require.NotNil(t, result.Recovery)
	require.NotEqual(t, "restored", result.Recovery.Outcome)
	require.Equal(t, "update.target-changed", result.Recovery.Code)
}

// Review R9-05: a config, secret or label file in the stack that links beside it
// refuses like one named beside it; an env file through the same link is captured.
func TestBesideStackLinkedResourceRefuses(t *testing.T) {
	for name, tc := range map[string]struct{ compose string }{
		"config":     {compose: withServiceKey("configs: [app_config]") + "configs:\n  app_config:\n    file: ./linked.env\n"},
		"secret":     {compose: withServiceKey("secrets: [app_secret]") + "secrets:\n  app_secret:\n    file: ./linked.env\n"},
		"label file": {compose: strings.Replace(lifecycleOriginal, "    env_file:", "    label_file: linked.env\n    env_file:", 1)},
		"env file":   {compose: strings.Replace(besideCompose, "../shared.env", "linked.env", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=original\n"), 0600))
			require.NoError(t, os.Symlink("../shared.env", filepath.Join(f.project.Path, "linked.env")))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(tc.compose), 0600))
			snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
			if name == "env file" {
				require.NoError(t, err)
				require.Len(t, snapshot.Outside, 1)
				return
			}
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
			require.Equal(t, "outside-project", problem.Problem.Binding.Reason)
		})
	}
}

// Review R9-08: a redeploy after a beside-stack edit records no point for the
// old baseline and reports that plainly, not as a persistence failure.
func TestBesideStackRedeployAfterEditReportsNoPoint(t *testing.T) {
	f := newLifecycleFixture(t)
	_, path, _, _ := besideLifecycle(t, f)
	require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=changed\n"), 0600))
	out := runDeployPoint(t, f, activity.RuntimeDeployProject)
	require.Equal(t, activityDTO.StatusSuccess, out.Status)
	require.NotNil(t, out.ImageLifecycle)
	require.Equal(t, "deploy.point-unavailable", out.ImageLifecycle.PointCode)
	require.Empty(t, lifecyclePoints(t, f))
}
