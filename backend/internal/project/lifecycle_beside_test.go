// Source: docklet-next/docs/design/stack-env-and-peers.md
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original regressions for hash-only inputs beside the stack directory inside the projects directory; review R1 fixes.

package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/loader"
	compose "github.com/compose-spec/compose-go/v2/types"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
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
	require.Equal(t, []dto.ServiceEligibility{{Service: "app", Eligible: true}}, eligibility.Services)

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

// Review R1-02: with a host path mapper, config and secret files carry Docker host
// paths; outside the stack they refuse instead of hashing a local look-alike path.
func TestBesideStackTranslatedConfigRefuses(t *testing.T) {
	f := newLifecycleFixture(t)
	mirror := filepath.Join(f.root, "mirror")
	require.NoError(t, f.service.settingsService.SetStringSetting(t.Context(), "projectsDirectory", f.root+":"+mirror))
	require.NoError(t, os.MkdirAll(mirror, 0700))
	for _, dir := range []string{f.root, mirror} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.conf"), []byte("EXAMPLE=public\n"), 0600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(withServiceKey("configs: [app_config]")+"configs:\n  app_config:\n    file: ../shared.conf\n"), 0600))
	_, err := f.service.lifecycleInputs(t.Context(), f.project)
	var problem *imageDTO.OperationError
	require.ErrorAs(t, err, &problem)
	require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
	require.Equal(t, "outside-project", problem.Problem.Binding.Reason)
}

// countLoads counts capture loads, so a test can prove a refusal came before Compose read anything.
func countLoads(t *testing.T) *int {
	t.Helper()
	original := lifecycleLoadCompose
	t.Cleanup(func() { lifecycleLoadCompose = original })
	loads := new(int)
	lifecycleLoadCompose = func(ctx context.Context, composeFile, projectName, projectsDirectory string, autoInjectEnv bool, pathMapper *projects.PathMapper, envOverride projects.EnvMap, configureLoader func(*loader.Options), lenient bool, dependencies *projectDTO.ComposeDependencies, services []string, prepare projects.PrepareProjectFunc) (*compose.Project, error) {
		*loads++
		return original(ctx, composeFile, projectName, projectsDirectory, autoInjectEnv, pathMapper, envOverride, configureLoader, lenient, dependencies, services, prepare)
	}
	return loads
}

// Review R2-01: an admitted beside-stack file is confined and size-checked before
// Compose loads (and reads) it.
func TestBesideStackCheckedBeforeComposeReads(t *testing.T) {
	for name, setup := range map[string]func(f *lifecycleFixture){
		"symlink out of root": func(f *lifecycleFixture) {
			target := filepath.Join(t.TempDir(), "elsewhere.env")
			require.NoError(t, os.WriteFile(target, []byte("SHARED_VALUE=elsewhere\n"), 0600))
			require.NoError(t, os.Symlink(target, filepath.Join(f.root, "shared.env")))
		},
		"oversize": func(f *lifecycleFixture) {
			require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE="+strings.Repeat("a", lifecycleInputBudget)+"\n"), 0600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			setup(f)
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(besideCompose), 0600))
			loads := countLoads(t)
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			require.Error(t, err)
			require.Zero(t, *loads, "Compose loaded before the beside-stack check")
		})
	}
}

// Review R2-01: a beside-stack path the scan cannot read literally is not admitted.
func TestBesideStackNonLiteralPathRefuses(t *testing.T) {
	f := newLifecycleFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.env"), []byte("SHARED_VALUE=original\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "../shared.env", "${SHARED_DIR:-..}/shared.env", 1)), 0600))
	_, err := f.service.lifecycleInputs(t.Context(), f.project)
	var problem *imageDTO.OperationError
	require.ErrorAs(t, err, &problem)
	require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
	require.Equal(t, imageDTO.Binding{Scope: "project", Reason: "outside-project"}, *problem.Problem.Binding)
}

// Review R2-02: a mapped config whose Docker host path falls inside the local
// stack directory never enters the writable files.
func TestBesideStackTranslatedConfigInsideStackRefuses(t *testing.T) {
	for _, kind := range []string{"configs", "secrets"} {
		t.Run(kind, func(t *testing.T) {
			f := newLifecycleFixture(t)
			require.NoError(t, f.service.settingsService.SetStringSetting(t.Context(), "projectsDirectory", f.root+":"+f.project.Path))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "local.conf"), []byte("EXAMPLE=public\n"), 0600))
			require.NoError(t, os.MkdirAll(filepath.Join(f.project.Path, "example-stack"), 0700))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "example-stack", "local.conf"), []byte("EXAMPLE=lookalike\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(withServiceKey(kind+": [app_file]")+kind+":\n  app_file:\n    file: ./local.conf\n"), 0600))
			snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
			if err == nil {
				for _, file := range snapshot.Files {
					require.NotContains(t, file.Path, "local.conf", "a mapped %s file entered the writable set", kind)
				}
			}
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
			require.Equal(t, "outside-project", problem.Problem.Binding.Reason)
		})
	}
}

// Review R3-04: a mapper made non-matching by an unrelated mount leaves the
// stack's identity-mounted config and secret files capturable.
func TestBesideStackIdentityMountedConfigStaysCapturable(t *testing.T) {
	f := newLifecycleFixture(t)
	original := lifecyclePathMapper
	t.Cleanup(func() { lifecyclePathMapper = original })
	lifecyclePathMapper = func(*ProjectService, context.Context) *projects.PathMapper {
		return projects.NewPathMapperFromMounts([]projects.HostMount{{Destination: f.root, Source: f.root}, {Destination: "/srv/elsewhere", Source: "/srv/host-elsewhere"}})
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "shared.conf"), []byte("EXAMPLE=public\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "local.conf"), []byte("EXAMPLE=public\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(withServiceKey("configs: [app_config]\n    secrets: [app_secret]")+"configs:\n  app_config:\n    file: ./local.conf\nsecrets:\n  app_secret:\n    file: ../shared.conf\n"), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	require.Contains(t, snapshot.Files, life.File{Path: "local.conf", Content: []byte("EXAMPLE=public\n"), Present: true})
	require.Len(t, snapshot.Outside, 1)
}

// Review R3-03: a mapped config path equal to a recorded env file still refuses.
func TestBesideStackMappedConfigMatchingRecordedEnvRefuses(t *testing.T) {
	f := newLifecycleFixture(t)
	original := lifecyclePathMapper
	t.Cleanup(func() { lifecyclePathMapper = original })
	host := filepath.Join(f.project.Path, "host")
	lifecyclePathMapper = func(*ProjectService, context.Context) *projects.PathMapper {
		return projects.NewPathMapperFromMounts([]projects.HostMount{{Destination: f.root, Source: host}})
	}
	// Docker reads host/example-stack/local.conf; a recorded env file has the same local path.
	recorded := filepath.Join(host, "example-stack", "local.conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(recorded), 0700))
	require.NoError(t, os.WriteFile(recorded, []byte("UNUSED=original\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "local.conf"), []byte("EXAMPLE=public\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(withServiceKey("configs: [app_config]")+"configs:\n  app_config:\n    file: ./local.conf\n"), 0600))
	labels := map[string]string{"com.docker.compose.project.working_dir": f.project.Path, "com.docker.compose.project.config_files": filepath.Join(f.project.Path, "compose.yaml"), projects.EnvironmentFileLabel: recorded}
	ctx := projects.WithComposeContainerLabels(t.Context(), func(context.Context) ([]map[string]string, error) { return []map[string]string{labels}, nil })
	_, err := f.service.lifecycleInputs(ctx, f.project)
	var problem *imageDTO.OperationError
	require.ErrorAs(t, err, &problem)
	require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
	require.Equal(t, "outside-project", problem.Problem.Binding.Reason)
}

// Review R3-02: beside-stack files share one budget before Compose loads.
func TestBesideStackAggregateBudgetBeforeComposeReads(t *testing.T) {
	f := newLifecycleFixture(t)
	half := []byte("SHARED_VALUE=" + strings.Repeat("a", lifecycleInputBudget*3/4) + "\n")
	for _, name := range []string{"shared.env", "other.env"} {
		require.NoError(t, os.WriteFile(filepath.Join(f.root, name), half, 0600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(besideCompose, "      - ../shared.env\n", "      - ../shared.env\n      - ../other.env\n", 1)), 0600))
	loads := countLoads(t)
	_, err := f.service.lifecycleInputs(t.Context(), f.project)
	lifecycleCode(t, err, "update.snapshot-unavailable")
	require.Zero(t, *loads)
}
