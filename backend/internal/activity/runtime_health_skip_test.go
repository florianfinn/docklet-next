// Source: docklet-next/issues/765
// Revision: 289d713c77785b9a06e54418fc64af4e5188f62e
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original real executor and Compose SDK control/settlement tests.

package activity_test

import (
	"context"
	"encoding/json"
	"errors"
	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/project"
	"github.com/florianfinn/docklet-next/backend/pkg/scheduler/runs"
	francistest "github.com/florianfinn/docklet-next/backend/pkg/utils/francis/testing"
	"go.getarcane.app/sys/crypto"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type healthSkipExecutor struct {
	base     activity.RuntimeExecutor
	returned chan *projects.HealthWaitSkip
	release  chan struct{}
	fail     bool
}

func (e *healthSkipExecutor) ExecuteRuntime(ctx context.Context, c activity.RuntimeCommand, output io.Writer) error {
	err := e.base.ExecuteRuntime(ctx, c, output)
	if !projects.HealthWaitSkipFromContext(ctx).Skipped() {
		return err
	}
	e.returned <- projects.HealthWaitSkipFromContext(ctx)
	<-e.release
	if e.fail {
		return errors.New("synthetic post-wait failure")
	}
	return err
}
func TestRuntimeHealthSkipSDKSettlement(t *testing.T) {
	for _, mode := range []string{"success", "cancel", "failure"} {
		t.Run(mode, func(t *testing.T) {
			f := newRuntimeServicesFixture(t, false)
			framework := francistest.New(t)
			gate := runs.NewAdmission(framework.Service(), t.Name())
			require.NoError(t, gate.Register(framework))
			francistest.Start(t, framework)
			f.images.SetImageAdmission(gate, nil)
			appContext, cancelApp := context.WithCancel(t.Context())
			t.Cleanup(cancelApp)
			executor := &healthSkipExecutor{base: f.adapter, returned: make(chan *projects.HealthWaitSkip, 1), release: make(chan struct{}), fail: mode == "failure"}
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(executor.release) }) }
			t.Cleanup(release)
			f.runtime = activity.NewRuntimeService(f.activity, f.adapter)
			generation, err := f.runtime.InitializeGeneration(t.Context())
			require.NoError(t, err)
			f.store = activity.RuntimeStoreBinding{StoreGeneration: generation, ExecutorGeneration: generation, ManagerID: "example-manager", RegistrationID: "example-registration", EnvironmentID: "0"}
			require.NoError(t, f.runtime.ConfigureLocal(activity.RuntimeLocalConfig{ApplicationContext: appContext, Store: f.store, Executor: executor}))
			f.project("example-project", "example-project", deployProgressCompose)
			f.http.setLabels(deployProgressLabels())
			f.http.onCall = func(w http.ResponseWriter, r *http.Request) bool { return healthSkipInspect(f.http, w, r) }
			initial := f.command(activity.RuntimeDeployProject, activity.RuntimeTarget{Kind: "stack", ID: "example-project"})
			initial.Options.Deploy = &projecttypes.DeployOptions{PullPolicy: "never"}
			f.run(initial)
			f.http.setLabels(runtimeCreatedLabels(t, f.http.snapshot()))
			crypto.InitEncryption(&crypto.Config{Environment: "test", EncryptionKey: "synthetic-lifecycle-encryption-key-32bytes"})
			var stored project.Project
			require.NoError(t, f.db.First(&stored, "id = ?", "example-project").Error)
			snapshot := &lifecycle.Snapshot{TargetID: stored.ID, TargetIdentity: lifecycle.Hash([]any{stored.ID, stored.CreatedAt, stored.Path}), RegistrationID: f.store.RegistrationID, RunID: initial.ProposedRunID, SavedRevision: "example-revision", Model: &compose.Project{Name: "example_stack", WorkingDir: stored.Path, ComposeFiles: []string{filepath.Join(stored.Path, "compose.yaml")}, Services: compose.Services{"app": {Name: "app", Image: "registry.example.com/app:1"}}}, Files: []lifecycle.File{{Path: "compose.yaml", Content: []byte(deployProgressCompose), Present: true}}, Services: map[string]lifecycle.ServiceImage{}}
			require.NoError(t, (lifecycle.Store{DB: f.db}).SaveBaseline(t.Context(), snapshot))
			var baseline lifecycle.Baseline
			require.NoError(t, f.db.First(&baseline, "target_id = ?", stored.ID).Error)
			entered := make(chan struct{})
			var once sync.Once
			var runID string
			f.http.mu.Lock()
			f.http.onCall = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/json") || strings.HasSuffix(r.URL.Path, "/containers/json") {
					return healthSkipInspect(f.http, w, r)
				}
				// The actual persisted eligibility effect is the barrier, not a timer or an inspect count.
				var rows []activity.Activity
				if err := f.db.Where("status = ?", "running").Find(&rows).Error; err != nil {
					return false
				}
				for _, row := range rows {
					if row.Metadata["healthWait"] != nil {
						once.Do(func() { close(entered) })
						<-r.Context().Done()
						return true
					}
				}
				return healthSkipInspect(f.http, w, r)
			}
			f.http.mu.Unlock()
			command := f.command(activity.RuntimeDeployProject, activity.RuntimeTarget{Kind: "stack", ID: "example-project"})
			command.Options.Deploy = &projecttypes.DeployOptions{PullPolicy: "never"}
			admitted, err := f.runtime.Admit(t.Context(), command)
			require.NoError(t, err)
			runID = admitted.ActivityID
			ref := activity.RuntimeRunReference{Store: f.store, RunID: runID}
			select {
			case <-entered:
			case <-time.After(15 * time.Second):
				t.Fatal("final inspect did not reach eligibility barrier")
			}
			var point lifecycle.Point
			require.NoError(t, f.db.Order("created_at DESC").First(&point, "target_id = ?", "example-project").Error)
			var waitingRow activity.Activity
			require.NoError(t, f.db.First(&waitingRow, "id = ?", runID).Error)
			answer, err := f.runtime.SkipHealthWait(t.Context(), ref)
			require.NoError(t, err)
			require.Equal(t, "accepted", answer.Result)
			select {
			case h := <-executor.returned:
				require.True(t, h.Skipped())
			case <-time.After(10 * time.Second):
				t.Fatal("skip did not release in-flight inspect")
			}
			answer, err = f.runtime.SkipHealthWait(t.Context(), ref)
			require.NoError(t, err)
			require.Equal(t, "already-requested", answer.Reason)
			if mode == "cancel" {
				_, err = f.runtime.Cancel(t.Context(), ref, command.Actor)
				require.NoError(t, err)
			}
			release()
			run, err := f.waitLocal(runID)
			require.NoError(t, err)
			expected := map[string]string{"success": "success", "cancel": "cancelled", "failure": "failed"}[mode]
			require.Equal(t, expected, string(run.Status))
			require.NotContains(t, run.Metadata, "healthWait")
			detail, err := f.runtime.GetRuntimeHubDetail(t.Context(), ref)
			require.NoError(t, err)
			var detailWarnings []activitytypes.Message
			for _, message := range detail.Messages {
				if message.Code == "deploy.health-wait-skipped" {
					detailWarnings = append(detailWarnings, message)
				}
			}
			if mode == "success" {
				require.Len(t, detailWarnings, 1)
				require.Equal(t, activitytypes.MessageLevelWarning, detailWarnings[0].Level)
				require.NotEmpty(t, detailWarnings[0].Payload["awaitingVerification"])
				healthSkipWebFixture(t, waitingRow.Metadata, run.Metadata, detailWarnings[0])
			} else {
				require.Empty(t, detailWarnings)
			}

			var warnings []activity.ActivityMessage
			require.NoError(t, f.db.Where("activity_id = ? AND code = ?", runID, "deploy.health-wait-skipped").Find(&warnings).Error)
			if mode == "success" {
				require.Len(t, warnings, 1)
				require.Equal(t, activitytypes.MessageLevelWarning, warnings[0].Level)
				raw, _ := json.Marshal(warnings[0].Payload["awaitingVerification"])
				require.JSONEq(t, `["app"]`, string(raw))
				require.Equal(t, "skipped", deployServiceRow(t, run.Metadata, "app")["health"])
			} else {
				require.Empty(t, warnings)
			}
			answer, err = f.runtime.SkipHealthWait(t.Context(), ref)
			require.NoError(t, err)
			if mode == "success" {
				require.Equal(t, "accepted", answer.Result)
			} else {
				require.Equal(t, "finished", answer.Reason)
			}
			var after lifecycle.Baseline
			require.NoError(t, f.db.First(&after, "target_id = ?", "example-project").Error)
			require.Equal(t, baseline.Payload, after.Payload)
			require.False(t, after.Available)
			status, err := f.projects.ImageBaselineStatus(t.Context(), stored.ID, f.store.RegistrationID)
			require.NoError(t, err)
			require.False(t, status.Available)
			require.Equal(t, "update.baseline-unavailable", status.Code)
			var pointAfter lifecycle.Point
			require.NoError(t, f.db.First(&pointAfter, "id = ?", point.ID).Error)
			require.Equal(t, point, pointAfter)
			var audits int64
			require.NoError(t, f.db.Model(&activity.ActivityMessage{}).Where("activity_id = ? AND code = ?", runID, "runtime.health-wait-skip-accepted").Count(&audits).Error)
			require.EqualValues(t, 1, audits)
		})
	}
}

// Lifecycle observation needs immutable image identity and platform, beyond Compose's wait fields.
func healthSkipInspect(f *runtimeHTTPFixture, w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/info") {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"OSType":"linux","Architecture":"x86_64"}`)
		return true
	}
	if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/json") {
		return false
	}
	imageID := "sha256:" + strings.Repeat("b", 64)
	w.Header().Set("Content-Type", "application/json")
	if strings.Contains(r.URL.Path, "/images/") {
		_ = json.NewEncoder(w).Encode(map[string]any{"Id": imageID, "Os": "linux", "Architecture": "amd64", "RepoTags": []string{"registry.example.com/app:1"}, "Config": map[string]any{}})
		return true
	}
	if !strings.Contains(r.URL.Path, "/containers/") || strings.HasSuffix(r.URL.Path, "/containers/json") {
		return false
	}
	f.mu.Lock()
	labels, running, id := f.labels, f.running, f.activeID
	f.mu.Unlock()
	state := "exited"
	if running {
		state = "running"
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "Image": imageID, "Name": "/example_stack-app-1", "Config": map[string]any{"Image": "registry.example.com/app:1", "Labels": labels}, "State": map[string]any{"Status": state, "Running": running}, "NetworkSettings": map[string]any{"Networks": map[string]any{}}})
	return true
}

// Row 8 at the real producer: DeployProject opens the skip only after the baseline invalidation
// committed; a failing invalidation keeps the previous baseline as it was and the skip closed.
func TestRuntimeHealthSkipRequiresConfirmedInvalidation(t *testing.T) {
	f := newRuntimeServicesFixture(t, false)
	framework := francistest.New(t)
	gate := runs.NewAdmission(framework.Service(), t.Name())
	require.NoError(t, gate.Register(framework))
	francistest.Start(t, framework)
	f.images.SetImageAdmission(gate, nil)
	appContext, cancelApp := context.WithCancel(t.Context())
	t.Cleanup(cancelApp)
	f.runtime = activity.NewRuntimeService(f.activity, f.adapter)
	generation, err := f.runtime.InitializeGeneration(t.Context())
	require.NoError(t, err)
	f.store = activity.RuntimeStoreBinding{StoreGeneration: generation, ExecutorGeneration: generation, ManagerID: "example-manager", RegistrationID: "example-registration", EnvironmentID: "0"}
	require.NoError(t, f.runtime.ConfigureLocal(activity.RuntimeLocalConfig{ApplicationContext: appContext, Store: f.store, Executor: f.adapter}))
	f.project("example-project", "example-project", deployProgressCompose)
	f.http.setLabels(deployProgressLabels())
	f.http.onCall = func(w http.ResponseWriter, r *http.Request) bool { return healthSkipInspect(f.http, w, r) }
	initial := f.command(activity.RuntimeDeployProject, activity.RuntimeTarget{Kind: "stack", ID: "example-project"})
	initial.Options.Deploy = &projecttypes.DeployOptions{PullPolicy: "never"}
	f.run(initial)
	f.http.setLabels(runtimeCreatedLabels(t, f.http.snapshot()))
	crypto.InitEncryption(&crypto.Config{Environment: "test", EncryptionKey: "synthetic-lifecycle-encryption-key-32bytes"})
	var stored project.Project
	require.NoError(t, f.db.First(&stored, "id = ?", "example-project").Error)
	snapshot := &lifecycle.Snapshot{TargetID: stored.ID, TargetIdentity: lifecycle.Hash([]any{stored.ID, stored.CreatedAt, stored.Path}), RegistrationID: f.store.RegistrationID, RunID: initial.ProposedRunID, SavedRevision: "example-revision", Model: &compose.Project{Name: "example_stack", WorkingDir: stored.Path, ComposeFiles: []string{filepath.Join(stored.Path, "compose.yaml")}, Services: compose.Services{"app": {Name: "app", Image: "registry.example.com/app:1"}}}, Files: []lifecycle.File{{Path: "compose.yaml", Content: []byte(deployProgressCompose), Present: true}}, Services: map[string]lifecycle.ServiceImage{}}
	require.NoError(t, (lifecycle.Store{DB: f.db}).SaveBaseline(t.Context(), snapshot))
	// The invalidation is the only update of deployment_baselines in this run; it fails.
	require.NoError(t, f.db.Callback().Update().Before("gorm:update").Register("example:fail-baseline-invalidation", func(db *gorm.DB) {
		if db.Statement.Table == (lifecycle.Baseline{}).TableName() {
			_ = db.AddError(errors.New("synthetic invalidation failure"))
		}
	}))
	t.Cleanup(func() { _ = f.db.Callback().Update().Remove("example:fail-baseline-invalidation") })

	var runID string
	ready := make(chan struct{})
	answers := make(chan string, 1)
	var once sync.Once
	f.http.mu.Lock()
	f.http.onCall = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/json") || strings.HasSuffix(r.URL.Path, "/containers/json") || !strings.Contains(r.URL.Path, "/containers/") {
			return healthSkipInspect(f.http, w, r)
		}
		<-ready
		// The final wait emits its Waiting rows and finishes setup before its first inspect, so once the
		// persisted row shows the health wait, a skip request reaches a final wait that already began.
		var row activity.Activity
		if f.db.First(&row, "id = ?", runID).Error == nil && row.Metadata["deployServices"] != nil && deployServiceRow(t, row.Metadata, "app")["health"] == "running" {
			once.Do(func() {
				answer, err := f.runtime.SkipHealthWait(r.Context(), activity.RuntimeRunReference{Store: f.store, RunID: runID})
				reason := "error"
				if err == nil {
					reason = answer.Result + ":" + answer.Reason
				}
				_, eligible := row.Metadata["healthWait"]
				if eligible {
					reason += ":eligible"
				}
				answers <- reason
			})
		}
		return healthSkipInspect(f.http, w, r)
	}
	f.http.mu.Unlock()
	command := f.command(activity.RuntimeDeployProject, activity.RuntimeTarget{Kind: "stack", ID: "example-project"})
	command.Options.Deploy = &projecttypes.DeployOptions{PullPolicy: "never"}
	admitted, err := f.runtime.Admit(t.Context(), command)
	require.NoError(t, err)
	runID = admitted.ActivityID
	close(ready)
	select {
	case answer := <-answers:
		require.Equal(t, "refused:not-waiting", answer)
	case <-time.After(30 * time.Second):
		t.Fatal("final wait did not reach the skip request")
	}
	run, err := f.waitLocal(runID)
	require.NoError(t, err)
	require.NotContains(t, run.Metadata, "healthWait")
	var warnings int64
	require.NoError(t, f.db.Model(&activity.ActivityMessage{}).Where("activity_id = ? AND code = ?", runID, "deploy.health-wait-skipped").Count(&warnings).Error)
	require.Zero(t, warnings)
}
