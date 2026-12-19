// Source: docklet-next/issues/853
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 env-write label write proofs: revision fence, all-or-none, verification and idempotence.

package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/event"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/acfs"
)

const envLabelMap = "# operator comment\nservices:\n  app:\n    image: registry.example.com/app:${TAG} # tag\n    labels:\n      example.one: keep\n"

var envLabelOperator = user.Actor{ID: "operator", Username: "operator"}

// envLabelFixture writes the primary Compose file (mode 0640) and returns the revision
// the eligibility read hands the switch.
func envLabelFixture(t *testing.T, compose string) (*lifecycleFixture, string) {
	t.Helper()
	f := newLifecycleFixture(t)
	path := filepath.Join(f.project.Path, "compose.yaml")
	require.NoError(t, os.WriteFile(path, []byte(compose), 0640))
	require.NoError(t, os.Chmod(path, 0640))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("TAG=1.0.0\n"), 0600))
	return f, envLabelRevision(t, f)
}

func envLabelRevision(t *testing.T, f *lifecycleFixture) string {
	t.Helper()
	eligibility, err := f.service.ImageUpdateEligibility(t.Context(), f.project.ID)
	require.NoError(t, err)
	require.Regexp(t, "^[a-f0-9]{64}$", eligibility.SavedRevision)
	return eligibility.SavedRevision
}

func envLabelCode(t *testing.T, err error) (int, string) {
	t.Helper()
	var problem *imageDTO.OperationError
	require.True(t, errors.As(err, &problem), "%v", err)
	return problem.Status, problem.Problem.Code
}

func envLabelSet(f *lifecycleFixture, revision string, enabled bool, services ...string) error {
	return f.service.SetEnvWriteLabel(f.t.Context(), f.project.ID, dto.EnvWriteRequest{Services: services, Enabled: enabled, ExpectedRevision: revision}, envLabelOperator)
}

// B6.3, B6.4: the service edits only the label line, keeps the file mode, refreshes the revision and logs the event.
func TestEnvWriteLabelServiceWritesOnlyTheLabel(t *testing.T) {
	f, revision := envLabelFixture(t, envLabelMap)
	require.NoError(t, envLabelSet(f, revision, true, "app"))
	want := strings.Replace(envLabelMap, "      example.one", "      "+envWriteLabel+": \"true\"\n      example.one", 1)
	require.Equal(t, want, lifecycleFile(t, f, "compose.yaml"))
	info, err := os.Stat(filepath.Join(f.project.Path, "compose.yaml"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0640), info.Mode().Perm())
	next := envLabelRevision(t, f)
	require.NotEqual(t, revision, next, "the eligibility read carries the new revision")
	var row event.Event
	require.NoError(t, f.db.Where("resource_id = ?", f.project.ID).Order("timestamp desc").First(&row).Error)
	require.Equal(t, "env_write_label", row.Metadata["action"])

	require.NoError(t, envLabelSet(f, next, false, "app"))
	require.Equal(t, envLabelMap, lifecycleFile(t, f, "compose.yaml"))

	list := "services:\n  app:\n    image: registry.example.com/app:${TAG}\n    labels:\n      - example=keep\n      - " + envWriteLabel + "=true\n"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(list), 0640))
	require.NoError(t, envLabelSet(f, envLabelRevision(t, f), false, "app"))
	require.Equal(t, "services:\n  app:\n    image: registry.example.com/app:${TAG}\n    labels:\n      - example=keep\n", lifecycleFile(t, f, "compose.yaml"))
}

// B6.7: every refusal form and an override file answer 422 and leave the file unchanged.
func TestEnvWriteLabelUnsupportedLeavesTheFile(t *testing.T) {
	for name, compose := range map[string]string{
		"flow labels":    "services:\n  app:\n    image: app:${TAG}\n    labels: { example: keep }\n",
		"service anchor": "services:\n  app: &base\n    image: app:${TAG}\n",
		"alias":          "x-env: &env\n  A: b\nservices:\n  app:\n    image: app:${TAG}\n    environment: *env\n",
		"multiline":      "services:\n  app:\n    image: app:${TAG}\n    labels:\n      " + envWriteLabel + ": |\n        false\n",
		"empty value":    "services:\n  app:\n    image: app:${TAG}\n    labels:\n      " + envWriteLabel + ":\n",
		"override file":  envLabelMap,
	} {
		t.Run(name, func(t *testing.T) {
			f, revision := envLabelFixture(t, envLabelMap)
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(compose), 0640))
			if name == "override file" {
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.override.yaml"), []byte("services:\n  app:\n    restart: always\n"), 0640))
			} else {
				revision = envLabelRevision(t, f)
			}
			status, code := envLabelCode(t, envLabelSet(f, revision, true, "app"))
			require.Equal(t, 422, status)
			require.Equal(t, "compose.label-edit-unsupported", code)
			require.Equal(t, compose, lifecycleFile(t, f, "compose.yaml"))
		})
	}
}

// B6.8: a splice with an extra change is refused by the verification, nothing is written.
func TestEnvWriteLabelVerifiesBeforeWriting(t *testing.T) {
	for name, extra := range map[string]func(string) string{
		"extra service key": func(s string) string {
			return strings.Replace(s, "    labels:\n", "    restart: always\n    labels:\n", 1)
		},
		"other label": func(s string) string { return strings.Replace(s, "example.one: keep", "example.one: changed", 1) },
		"image":       func(s string) string { return strings.Replace(s, "app:${TAG}", "app:2", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			f, revision := envLabelFixture(t, envLabelMap)
			splice := envWriteSplice
			envWriteSplice = func(base []byte, services []string, allow bool) ([]byte, bool) {
				out, ok := splice(base, services, allow)
				return []byte(extra(string(out))), ok
			}
			t.Cleanup(func() { envWriteSplice = splice })
			status, code := envLabelCode(t, envLabelSet(f, revision, true, "app"))
			require.Equal(t, 422, status)
			require.Equal(t, "compose.label-edit-unsupported", code)
			require.Equal(t, envLabelMap, lifecycleFile(t, f, "compose.yaml"))
		})
	}
}

// The model proof alone refuses a change the plain tree cannot see as a label edit.
func TestEnvWriteLabelModelVerification(t *testing.T) {
	f, _ := envLabelFixture(t, envLabelMap)
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	index := -1
	for i, file := range snapshot.Files {
		if file.Path == "compose.yaml" {
			index = i
		}
	}
	require.GreaterOrEqual(t, index, 0)
	good, ok := editEnvWriteGroup(snapshot.Files[index].Content, []string{"app"}, true)
	require.True(t, ok)
	require.True(t, verifyEnvWriteModel(snapshot, index, good, []string{"app"}, true, false))
	require.False(t, verifyEnvWriteModel(snapshot, index, good, []string{"app"}, false, false))
	require.False(t, verifyEnvWriteModel(snapshot, index, []byte(strings.Replace(string(good), "keep", "other", 1)), []string{"app"}, true, false))
}

// B6.10: a second service that cannot be edited refuses the whole group.
func TestEnvWriteLabelGroupAllOrNone(t *testing.T) {
	compose := "services:\n  app:\n    image: app:${TAG}\n  worker:\n    image: app:${TAG}\n    labels: { example: keep }\n"
	f, revision := envLabelFixture(t, compose)
	status, code := envLabelCode(t, envLabelSet(f, revision, true, "app", "worker"))
	require.Equal(t, 422, status)
	require.Equal(t, "compose.label-edit-unsupported", code)
	require.Equal(t, compose, lifecycleFile(t, f, "compose.yaml"))
}

// B6.15: the desired state already present answers success without a write.
func TestEnvWriteLabelIdempotentWithoutWrite(t *testing.T) {
	compose := strings.Replace(envLabelMap, "      example.one", "      "+envWriteLabel+": true\n      example.one", 1)
	f, revision := envLabelFixture(t, compose)
	writes := 0
	write := lifecycleWriteFile
	lifecycleWriteFile = func(ctx context.Context, root, path string, data []byte, options acfs.WriteOptions) error {
		writes++
		return write(ctx, root, path, data, options)
	}
	t.Cleanup(func() { lifecycleWriteFile = write })
	require.NoError(t, envLabelSet(f, revision, true, "app"))
	require.Error(t, envLabelSet(f, revision, false, "unknown"), "an unknown service never writes")
	require.Equal(t, 0, writes)
	require.Equal(t, compose, lifecycleFile(t, f, "compose.yaml"))
}

// B6.1: an editor save after the eligibility read makes the switch answer 409; the file keeps the editor bytes.
func TestEnvWriteLabelEditorSaveConflict(t *testing.T) {
	f, revision := envLabelFixture(t, envLabelMap)
	editor := strings.Replace(envLabelMap, "keep", "edited", 1)
	_, err := f.service.UpdateProject(t.Context(), f.project.ID, nil, &editor, nil, nil, envLabelOperator)
	require.NoError(t, err)
	status, code := envLabelCode(t, envLabelSet(f, revision, true, "app"))
	require.Equal(t, 409, status)
	require.Equal(t, "compose.revision-conflict", code)
	require.Equal(t, editor, lifecycleFile(t, f, "compose.yaml"))
}

// B6.1, B6.2: the revision is compared inside contentMu. A writer holding the fence
// (editor save, lifecycleWrite) changes the file first; the switch then refuses.
func TestEnvWriteLabelRevisionFence(t *testing.T) {
	f, revision := envLabelFixture(t, envLabelMap)
	editor := strings.Replace(envLabelMap, "keep", "edited", 1)
	f.service.contentMu.Lock()
	locked := true
	defer func() {
		if locked {
			f.service.contentMu.Unlock()
		}
	}()
	done := make(chan error, 1)
	go func() { done <- envLabelSet(f, revision, true, "app") }()
	blocked := false
	for i := 0; i < 1000 && !blocked; i++ {
		select {
		case err := <-done:
			require.Fail(t, "the switch finished while another writer held contentMu", "%v", err)
		default:
		}
		buf := make([]byte, 1<<20)
		for _, stack := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
			if strings.Contains(stack, "SetEnvWriteLabel") && strings.Contains(stack, "sync.(*Mutex).Lock") {
				blocked = true
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	require.True(t, blocked, "the switch waits for contentMu")
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(editor), 0640))
	f.service.contentMu.Unlock()
	locked = false
	status, code := envLabelCode(t, <-done)
	require.Equal(t, 409, status)
	require.Equal(t, "compose.revision-conflict", code)
	require.Equal(t, editor, lifecycleFile(t, f, "compose.yaml"))
}

func TestEnvWriteLabelRequestValidation(t *testing.T) {
	f, revision := envLabelFixture(t, envLabelMap)
	for name, request := range map[string]dto.EnvWriteRequest{
		"no services": {ExpectedRevision: revision},
		"duplicate":   {Services: []string{"app", "app"}, ExpectedRevision: revision},
		"revision":    {Services: []string{"app"}, ExpectedRevision: "stale"},
	} {
		status, code := envLabelCode(t, f.service.SetEnvWriteLabel(t.Context(), f.project.ID, request, envLabelOperator))
		require.Equal(t, 400, status, name)
		require.Equal(t, "update.invalid-target", code, name)
	}
	status, _ := envLabelCode(t, f.service.SetEnvWriteLabel(t.Context(), f.project.ID, dto.EnvWriteRequest{Services: []string{"app"}, ExpectedRevision: revision}, user.SystemUser))
	require.Equal(t, 400, status)
	require.Equal(t, envLabelMap, lifecycleFile(t, f, "compose.yaml"))
}
