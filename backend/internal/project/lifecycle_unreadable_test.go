// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 honest unreadable lifecycle reasons.

package project

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func lifecycleUnreadableDetail(t *testing.T, err error) *imageDTO.Unreadable {
	t.Helper()
	problem, ok := errors.AsType[*imageDTO.OperationError](err)
	require.True(t, ok, "%v", err)
	require.Equal(t, "update.snapshot-unavailable", problem.Problem.Code)
	require.NotNil(t, problem.Problem.Unreadable)
	return problem.Problem.Unreadable
}

func lockLifecycleFile(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.Chmod(path, 0))
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
}

// BE1.1: a beside-stack file at mode 000 stops the update as snapshot-unavailable
// naming the file relative to the projects directory, with zero effects.
func TestBesideStackUnreadableNamesTheFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	f := newLifecycleFixture(t)
	ctx, path, snapshot, intent := besideLifecycle(t, f)
	lockLifecycleFile(t, path)
	require.Equal(t, &imageDTO.Unreadable{Kind: "beside-stack", File: "shared.env"}, lifecycleUnreadableDetail(t, f.service.checkLifecycleExternal(ctx, snapshot)))
	_, err := f.service.ExecuteImageLifecycle(ctx, f.project.ID, uuid.NewString(), f.registration, intent, user.Actor{ID: "operator"})
	require.Equal(t, "beside-stack", lifecycleUnreadableDetail(t, err).Kind)
	require.Zero(t, f.deploys)
	require.Equal(t, besideCompose, lifecycleFile(t, f, "compose.yaml"))
}

// BE1.3: the preflight baseline check keeps the honest code instead of config-drift.
func TestPreflightUnreadableBaselineInputIsNotDrift(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	f := newLifecycleFixture(t)
	ctx, path, snapshot, _ := besideLifecycle(t, f)
	lockLifecycleFile(t, path)
	_, err := f.service.PrepareImageLifecycle(ctx, f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: snapshot.SavedRevision})
	require.Equal(t, &imageDTO.Unreadable{Kind: "beside-stack", File: "shared.env"}, lifecycleUnreadableDetail(t, err))
}

// BE1.2: changed bytes stay a change; only a read failure is named.
func TestBesideStackChangedBytesStayTargetChanged(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx, path, snapshot, _ := besideLifecycle(t, f)
	require.NoError(t, os.WriteFile(path, []byte("SHARED_VALUE=changed\n"), 0o600))
	lifecycleCode(t, f.service.checkLifecycleExternal(ctx, snapshot), "update.target-changed")
	require.NoError(t, os.Remove(path))
	lifecycleCode(t, f.service.checkLifecycleExternal(ctx, snapshot), "update.target-changed")
}

// BE1.2/BE1.1 for recorded --env-file inputs: missing or outside inputs are a
// change (nil), an unreadable one is named stack- or projects-relative.
func TestRecordedInputUnreadableClassification(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	root := t.TempDir()
	stack := filepath.Join(root, "example-stack")
	require.NoError(t, os.MkdirAll(filepath.Join(stack, "env"), 0o700))
	inside, shared, outside := filepath.Join(stack, "env", "app.env"), filepath.Join(root, "shared.env"), filepath.Join(t.TempDir(), "elsewhere.env")
	for _, path := range []string{inside, shared, outside} {
		require.NoError(t, os.WriteFile(path, []byte("SYNTHETIC=1\n"), 0o600))
	}
	input := func(path string) []life.ExternalInput { return []life.ExternalInput{{Path: path}} }
	require.Nil(t, lifecycleRecordedUnreadable(root, stack, input(inside)), "a readable input is no read failure")
	require.Nil(t, lifecycleRecordedUnreadable(root, stack, input(filepath.Join(stack, "missing.env"))), "a missing input is a change")
	lockLifecycleFile(t, outside)
	require.Nil(t, lifecycleRecordedUnreadable(root, stack, input(outside)), "an input outside the projects directory is a change")
	lockLifecycleFile(t, inside)
	require.Equal(t, &imageDTO.Unreadable{Kind: "recorded-input", File: "env/app.env"}, lifecycleUnreadableDetail(t, lifecycleRecordedUnreadable(root, stack, input(inside))))
	lockLifecycleFile(t, shared)
	require.Equal(t, &imageDTO.Unreadable{Kind: "recorded-input", File: "shared.env"}, lifecycleUnreadableDetail(t, lifecycleRecordedUnreadable(root, stack, input(shared))))
}

// BE1.4 (producer side): a file that is not a safe relative path is dropped, the kind stays.
func TestLifecycleUnreadableDropsUnsafeFiles(t *testing.T) {
	for _, file := range []string{"/srv/example/.env", "../shared.env", "a\nb", ""} {
		require.Equal(t, &imageDTO.Unreadable{Kind: "recorded-input"}, lifecycleUnreadableDetail(t, lifecycleUnreadable("recorded-input", file)), file)
	}
}
