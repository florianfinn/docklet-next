// Source: docklet-next/issues/655
// Revision: 855c6a7f46fb9a7e2f4c3cc875b9f6e6d70e405d
// Retrieved: 2026-11-26
// License: Apache-2.0
// Deviations: Original per-service deploy stage observation and behavioural coverage; effective build plan rebinding.

package projects

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/stretchr/testify/require"
)

func serviceRows(t *testing.T, patch map[string]any) map[string]map[string]any {
	t.Helper()
	rows := map[string]map[string]any{}
	for _, row := range patch["deployServices"].(map[string]any)["services"].([]map[string]any) {
		rows[row["name"].(string)] = row
	}
	return rows
}

func stageProject() *composetypes.Project {
	return &composetypes.Project{Name: "example", Services: composetypes.Services{
		"app":     {Name: "app", Image: "example/app:1", HealthCheck: &composetypes.HealthCheckConfig{Test: []string{"CMD", "true"}}},
		"worker":  {Name: "worker", Image: "example/worker:1", HealthCheck: &composetypes.HealthCheckConfig{Disable: true}},
		"builder": {Name: "builder", Image: "example-builder", Build: &composetypes.BuildConfig{Context: "."}},
	}}
}

func TestDeployServiceRowsFollowStagesPerService(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.ConfigureProject(stageProject())
	r.Phase("pull")
	r.ObservePull("example/app:1", deployFrame("abcdef012345", "Already exists", ""))
	r.ObservePull("example/app:1", deployFrame("abcdef012346", "Downloading", `{"current":30,"total":120}`))
	r.Build("builder", deployStageRunning)
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Equal(t, map[string]any{"layersDone": 1, "layersTotal": 2, "bytesDone": int64(30), "bytesTotal": int64(120)}, rows["app"]["pull"])
	require.Equal(t, true, rows["app"]["check"])
	require.Equal(t, false, rows["worker"]["check"], "a disabled healthcheck is known to be absent")
	require.NotContains(t, rows["builder"], "check", "without a declaration the image may still define a healthcheck")
	require.NotContains(t, rows["worker"], "pull", "an image without observed layers claims no pull")
	require.Equal(t, deployStageRunning, rows["builder"]["build"])

	r.Build("builder", deployStageDone)
	r.Phase("deploy")
	r.On(
		api.Resource{ID: "Container example-app-1", Text: api.StatusCreating, Status: api.Working},
		api.Resource{ID: "Container example-app-1", Text: api.StatusCreated, Status: api.Done},
		api.Resource{ID: "Container example-app-1", Text: api.StatusStarting, Status: api.Working},
		api.Resource{ID: "Container example-app-1", Text: api.StatusStarted, Status: api.Done},
		api.Resource{ID: "Container example-app-1", Text: api.StatusWaiting, Status: api.Working},
		api.Resource{ID: "Container example-worker-1", Text: api.StatusRunning, Status: api.Done},
		api.Resource{ID: "Container example-worker-2", Text: api.StatusStarting, Status: api.Working},
		api.Resource{ID: "Container example-builder-1", Text: "Recreate", Status: api.Working},
		api.Resource{ID: "Container example-builder-1", Text: "Recreated", Status: api.Done},
		api.Resource{ID: "Container example-builder-1", Text: "boom", Status: api.Error},
		api.Resource{ID: "Network example_default", Text: api.StatusCreating, Status: api.Working},
	)
	r.Flush(true)
	rows = serviceRows(t, patch)
	require.Equal(t, deployStageDone, rows["app"]["create"])
	require.Equal(t, deployStageDone, rows["app"]["start"])
	require.Equal(t, deployStageRunning, rows["app"]["health"])
	require.Equal(t, deployStageRunning, rows["worker"]["start"], "a replica still starting keeps the service running")
	require.NotContains(t, rows["worker"], "create", "an unchanged container reports no create")
	require.Equal(t, deployStageDone, rows["builder"]["build"])
	require.Equal(t, deployStageError, rows["builder"]["start"], "an error after create belongs to start")

	r.On(api.Resource{ID: "Container example-app-1", Text: api.StatusHealthy, Status: api.Done}, api.Resource{ID: "Container example-worker-2", Text: api.StatusError, Status: api.Error})
	r.Flush(true)
	rows = serviceRows(t, patch)
	require.Equal(t, deployStageDone, rows["app"]["health"])
	require.Equal(t, deployStageError, rows["worker"]["start"], "a failing replica wins over a started one")
}

func TestDeployServiceRowsBoundsAndRebinding(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.Phase("deploy")
	r.On(api.Resource{ID: "Container app", Text: api.StatusStarting, Status: api.Working})
	r.Flush(true)
	require.NotContains(t, patch, "deployServices", "rows come only from the Compose model")

	services := composetypes.Services{}
	for i := range 70 {
		name := fmt.Sprintf("svc-%02d", i)
		services[name] = composetypes.ServiceConfig{Name: name}
	}
	r.ConfigureProject(&composetypes.Project{Name: "example", Services: services})
	r.ConfigureProject(&composetypes.Project{Name: "example", Services: services})
	r.Flush(true)
	result := patch["deployServices"].(map[string]any)
	rows := result["services"].([]map[string]any)
	require.Len(t, rows, deployServiceRowLimit)
	require.Equal(t, true, result["truncated"])
	require.Equal(t, "svc-00", rows[0]["name"], "rows are ordered by name")
	require.Len(t, r.services, 70, "rebinding replaces instead of appending")
	r.ObserveUpFailure(errors.New("container example-svc-68-1 is unhealthy"))
	r.Flush(true)
	result = patch["deployServices"].(map[string]any)
	rows = result["services"].([]map[string]any)
	require.Len(t, rows, deployServiceRowLimit)
	require.Equal(t, true, result["truncated"])
	names := []string{}
	for _, row := range rows {
		names = append(names, row["name"].(string))
	}
	require.Contains(t, names, "svc-68", "a failing service beyond the cap stays visible")
	require.True(t, slices.IsSorted(names), "rows stay ordered by name")
	require.Equal(t, "unhealthy", serviceRows(t, patch)["svc-68"]["failure"])
	for i := range 70 {
		r.ObserveUpFailure(fmt.Errorf("container example-svc-%02d-1 is unhealthy", i))
	}
	r.Flush(true)
	result = patch["deployServices"].(map[string]any)
	rows = result["services"].([]map[string]any)
	require.Len(t, rows, deployServiceRowLimit, "failures alone fill the cap; the error box notes more may be hidden")
	require.Equal(t, true, result["truncated"])
	for _, row := range rows {
		require.Equal(t, "unhealthy", row["failure"])
	}
	r.failures = nil

	project := stageProject()
	r.ConfigureProject(project)
	builder := project.Services["builder"]
	builder.Image = "example-builder:resolved"
	project.Services["builder"] = builder
	r.ConfigureProject(project)
	r.Phase("pull")
	r.ObservePull("example-builder:resolved", deployFrame("abcdef012345", "Pull complete", ""))
	r.Flush(true)
	require.NotContains(t, patch["deployServices"], "truncated")
	require.Equal(t, 1, serviceRows(t, patch)["builder"]["pull"].(map[string]any)["layersDone"], "rebinding follows the resolved image")
	r.Phase("deploy")
	r.On(api.Resource{ID: "Container example-app-1", Text: api.StatusRunning, Status: api.Done})
	r.Flush(true)
	require.Equal(t, deployStageDone, serviceRows(t, patch)["app"]["start"], "an unchanged running container counts as started")
}

// Update runs pull digest pins whose references differ from the Compose image.
func TestDeployServiceRowsFollowBoundPins(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	pin := "registry.example.com/app@sha256:" + fmt.Sprintf("%064d", 1)
	observe := r.BindImage("app", pin)
	observe(deployFrame("abcdef012345", "Downloading", `{"current":5,"total":10}`))
	r.Flush(true)
	require.Equal(t, map[string]any{"layersDone": 0, "layersTotal": 1, "bytesDone": int64(5), "bytesTotal": int64(10)}, serviceRows(t, patch)["app"]["pull"], "a bound pin yields a row before the Compose model is known")

	project := stageProject()
	r.ConfigureProject(project)
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Len(t, rows, 3)
	require.Equal(t, 1, rows["app"]["pull"].(map[string]any)["layersTotal"], "the binding survives rebinding to the Compose image")
}

// A pin pull belongs to its bound service; another row that names the same reference keeps no
// download segment, also when the pull fails before deploy.
func TestDeployServicePinProgressStaysOnBoundService(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	pin := "registry.example.com/app@sha256:" + fmt.Sprintf("%064d", 1)
	r.ConfigureProject(&composetypes.Project{Name: "example", Services: composetypes.Services{
		"app":  {Name: "app", Image: "registry.example.com/app:1.0.0"},
		"side": {Name: "side", Image: pin},
	}})
	observe := r.BindImage("app", pin)
	observe(deployFrame("abcdef012345", "Downloading", `{"current":1,"total":2}`))
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Contains(t, rows["app"], "pull")
	require.NotContains(t, rows["side"], "pull")
}

// Two Compose tags can resolve to the same immutable reference. If the second
// request fails before its first daemon frame, only the first row has progress.
func TestDeployServiceSharedPinFailureKeepsRowsSeparate(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	pin := "registry.example.com/app@sha256:" + fmt.Sprintf("%064d", 1)
	first := r.BindImage("app", pin)
	first(deployFrame("abcdef012345", "Pull complete", ""))
	r.ImageOutcome("app", pin, DeployImagePulled)
	r.BindImage("worker", pin)
	r.Flush(true)

	rows := serviceRows(t, patch)
	require.Equal(t, map[string]any{"layersDone": 1, "layersTotal": 1}, rows["app"]["pull"])
	require.Equal(t, "pulled", rows["app"]["image"])
	require.NotContains(t, rows["worker"], "pull")
	require.NotContains(t, rows["worker"], "image")
	require.Equal(t, map[string]any{"v": 1, "images": 1, "layersDone": 1, "layersTotal": 1}, patch["deployPull"])
	logDeployServiceMetadata(t, patch)
}

func TestDeployServiceSecondPinPublishesFirstFrameBeforeFlush(t *testing.T) {
	now := time.Unix(100, 0)
	var patches []map[string]any
	var frames []string
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patches = append(patches, p) }, func() time.Time { return now })
	pin := "registry.example.com/app@sha256:" + fmt.Sprintf("%064d", 1)
	send := func(observe func([]byte), status, detail string) {
		frame := deployFrame("abcdef012345", status, detail)
		frames = append(frames, string(frame))
		observe(frame)
	}

	r.ConfigureProject(stageProject())
	send(r.BindImage("app", pin), "Pull complete", "")
	r.ImageOutcome("app", pin, DeployImagePulled)
	require.Len(t, patches, 1)

	now = now.Add(100 * time.Millisecond)
	second := r.BindImage("worker", pin)
	send(second, "Downloading", `{"current":5,"total":20}`)
	t.Logf("daemon frames: %q", frames)
	require.Len(t, frames, 2, "the second request delivered a daemon frame")
	require.Len(t, patches, 2, "the second attempt's first frame publishes inside the throttle window")
	rows := serviceRows(t, patches[1])
	require.Equal(t, map[string]any{"layersDone": 1, "layersTotal": 1}, rows["app"]["pull"])
	require.Equal(t, map[string]any{"layersDone": 0, "layersTotal": 1, "bytesDone": int64(5), "bytesTotal": int64(20)}, rows["worker"]["pull"])
	require.Equal(t, map[string]any{"v": 1, "images": 1, "layersDone": 1, "layersTotal": 1, "bytesDone": int64(5), "bytesTotal": int64(20)}, patches[1]["deployPull"], "run totals still count the layer once by reference")
	logDeployServiceMetadata(t, patches[1])

	send(second, "Pull complete", "")
	require.Len(t, patches, 2, "subsequent frames still obey the throttle")
	r.Flush(true)
	require.Len(t, patches, 3)
	require.Equal(t, 1, serviceRows(t, patches[2])["worker"]["pull"].(map[string]any)["layersDone"])
}

func TestDeployServicePinRetryStartsFresh(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	pin := "registry.example.com/app@sha256:" + fmt.Sprintf("%064d", 1)
	previous := r.BindImage("app", pin)
	previous(deployFrame("abcdef012345", "Pull complete", ""))
	r.ImageOutcome("app", pin, DeployImagePulled)

	retry := r.BindImage("app", pin)
	previous(deployFrame("abcdef012346", "Pull complete", ""))
	r.ObservePull(pin, deployFrame("abcdef012347", "Pull complete", ""))
	r.Flush(true)
	row := serviceRows(t, patch)["app"]
	require.NotContains(t, row, "pull", "neither an older attempt nor an unbound pull can populate the retry")
	require.NotContains(t, row, "image", "retrying clears the prior attempt's outcome")

	retry(deployFrame("abcdef012345", "Downloading", `{"current":1,"total":2}`))
	require.Equal(t, map[string]any{"layersDone": 0, "layersTotal": 1, "bytesDone": int64(1), "bytesTotal": int64(2)}, serviceRows(t, patch)["app"]["pull"])
	require.Equal(t, 1, r.pinPull.layers, "rebinding released the previous attempt's layers")
}

func TestDeployServicePinProgressRetentionIsBounded(t *testing.T) {
	now := time.Unix(100, 0)
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, func() time.Time { return now })
	pin := "registry.example.com/app@sha256:" + fmt.Sprintf("%064d", 1)
	for i := range 65 {
		observe := r.BindImage(fmt.Sprintf("service-%02d", i), pin)
		observe(deployFrame("abcdef012345", "Downloading", `{"current":1,"total":2}`))
	}
	require.Len(t, r.pinPull.images, 64)
	require.True(t, r.pinPull.incomplete)
	observe := r.BindImage("app", pin)
	r.BindImage("service-63", pin) // Release one tracker slot.
	for i := range 513 {
		observe(deployFrame(fmt.Sprintf("%012x", i), "Downloading", `{"current":1,"total":2}`))
	}
	r.Flush(true)
	require.Equal(t, 512, r.pinPull.layers)
	require.Equal(t, map[string]any{"layersDone": 0, "layersTotal": 449}, serviceRows(t, patch)["app"]["pull"])
	require.Equal(t, 512, patch["deployPull"].(map[string]any)["layersTotal"])
}

func logDeployServiceMetadata(t *testing.T, patch map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(patch["deployServices"])
	require.NoError(t, err)
	t.Logf("deployServices: %s", encoded)
}

func TestDeployServiceBindingKeepsFirstPullUnthrottled(t *testing.T) {
	now := time.Unix(100, 0)
	var patches []map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patches = append(patches, p) }, func() time.Time { return now })
	r.ConfigureProject(stageProject())
	observe := r.BindImage("app", "example/app:1")
	observe(deployFrame("abcdef012345", "Downloading", `{"current":1,"total":2}`))
	require.Len(t, patches, 1, "binding must not consume the first patch")
	require.NotNil(t, patches[0]["deployPull"])
	require.Contains(t, patches[0], "deployServices")
}

// Compose 5.6 reports a failed create under its structured replica ID, not the container name.
func TestDeployServiceRowsCreateErrorAndPreparedBoundary(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.ConfigureProject(stageProject())
	r.Flush(true)
	require.NotContains(t, patch["deployServices"], "prepared", "preparation is still open")
	r.Phase("deploy")
	r.On(
		api.Resource{ID: "Container example-app-1", Text: api.StatusCreating, Status: api.Working},
		api.Resource{ID: "service:app:1", Text: "create failed", Status: api.Error},
		api.Resource{ID: "service:unknown:1", Text: "ignored", Status: api.Error},
		api.Resource{ID: "service:worker:x", Text: "ignored", Status: api.Error},
	)
	r.Flush(true)
	require.Equal(t, true, patch["deployServices"].(map[string]any)["prepared"])
	rows := serviceRows(t, patch)
	require.Equal(t, deployStageError, rows["app"]["create"], "the structured create error reaches its service")
	require.NotContains(t, rows["worker"], "create")
	require.Len(t, rows, 3, "unknown services gain no rows")
}

func TestDeployServiceFirstPullSurvivesEarlierRowTick(t *testing.T) {
	now := time.Unix(100, 0)
	var patches []map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patches = append(patches, p) }, func() time.Time { return now })
	r.ConfigureProject(stageProject())
	r.Flush(false)
	require.Len(t, patches, 1, "the periodic tick publishes the bound rows")
	now = now.Add(100 * time.Millisecond)
	r.ObservePull("example/app:1", deployFrame("abcdef012345", "Downloading", `{"current":1,"total":2}`))
	require.Len(t, patches, 2, "the first pull frame is not throttled by the row tick")
	require.NotNil(t, patches[1]["deployPull"])
	r.ObservePull("example/app:1", deployFrame("abcdef012345", "Downloading", `{"current":2,"total":2}`))
	require.Len(t, patches, 2, "later frames keep the throttle")
}

func TestDeployServiceBindingCapIsStable(t *testing.T) {
	services := composetypes.Services{}
	for i := range 600 {
		name := fmt.Sprintf("svc-%03d", i)
		services[name] = composetypes.ServiceConfig{Name: name}
	}
	r := NewDeployReporter(func(string, bool) {}, func(map[string]any) {}, time.Now)
	for range 5 {
		r.ConfigureProject(&composetypes.Project{Name: "example", Services: services})
		require.Len(t, r.services, 512)
		require.Equal(t, "svc-000", r.services[0].name)
		require.Equal(t, "svc-511", r.services[511].name, "the cap keeps the first services by name")
	}
}

// Compose 5.6 waits on service_completed_successfully with Waiting, then Exited on a zero exit code.
func TestDeployServiceRowsRecordCompletedOneShot(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.ConfigureProject(stageProject())
	r.Phase("deploy")
	r.On(
		api.Resource{ID: "Container example-builder-1", Text: api.StatusStarted, Status: api.Done},
		api.Resource{ID: "Container example-builder-1", Text: api.StatusWaiting, Status: api.Working},
		api.Resource{ID: "Container example-builder-1", Text: api.StatusExited, Status: api.Done},
		api.Resource{ID: "Container example-worker-1", Text: api.StatusWaiting, Status: api.Working},
		api.Resource{ID: "Container example-worker-1", Text: "dependency failed", Status: api.Error},
	)
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Equal(t, deployStageDone, rows["builder"]["health"])
	require.Equal(t, true, rows["builder"]["completed"], "a successful one-shot exit is a confirmed completion")
	require.Equal(t, deployStageError, rows["worker"]["health"], "a failed wait stays an error even with a disabled healthcheck")
	require.NotContains(t, rows["worker"], "completed")
}

func TestDeployServicePreparedBoundaryIsExplicit(t *testing.T) {
	now := time.Unix(100, 0)
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, func() time.Time { return now })
	r.ConfigureProject(stageProject())
	r.Flush(false)
	require.NotContains(t, patch["deployServices"], "prepared")
	now = now.Add(100 * time.Millisecond)
	r.Phase("deploy")
	now = now.Add(time.Second)
	r.Flush(false)
	require.Equal(t, true, patch["deployServices"].(map[string]any)["prepared"], "the boundary is published after a tick drained the rows")

	failed := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	failed.ConfigureProject(stageProject())
	failed.PrepareFailed()
	failed.Flush(true)
	require.NotContains(t, patch["deployServices"], "prepared", "a failed preparation never claims its pulls were not needed")
}

// Compose can finish a dependency wait before its project-wide --wait pass emits Waiting again.
func TestDeployServiceCompletionSurvivesRepeatedWait(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.ConfigureProject(stageProject())
	r.Phase("deploy")
	r.On(
		api.Resource{ID: "Container example-worker-1", Text: api.StatusStarted, Status: api.Done},
		api.Resource{ID: "Container example-worker-1", Text: api.StatusWaiting, Status: api.Working},
		api.Resource{ID: "Container example-worker-1", Text: api.StatusExited, Status: api.Done},
		api.Resource{ID: "Container example-worker-1", Text: api.StatusWaiting, Status: api.Working},
		api.Resource{ID: "Container example-app-1", Text: "sibling failed", Status: api.Error},
	)
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Equal(t, deployStageDone, rows["worker"]["health"], "a repeated wait keeps the confirmed completion")
	require.Equal(t, true, rows["worker"]["completed"])
	require.Equal(t, false, rows["worker"]["check"])
	r.On(api.Resource{ID: "Container example-worker-1", Text: "later failure", Status: api.Error})
	r.Flush(true)
	require.Equal(t, deployStageError, serviceRows(t, patch)["worker"]["health"], "a later explicit error still wins")
}

// The effective model can change when preparation resolves build images.
func TestDeployServiceBuildPlansRecomputed(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.BindImage("binding-only", "example/extra:1")
	r.Flush(true)
	require.NotContains(t, patch["deployServices"], "plan")
	project := stageProject()
	r.ConfigureProject(project)
	r.Flush(true)
	require.Equal(t, true, patch["deployServices"].(map[string]any)["plan"])
	rows := serviceRows(t, patch)
	require.Equal(t, true, rows["builder"]["planBuild"])
	require.NotContains(t, rows["app"], "planBuild")
	require.NotContains(t, rows["binding-only"], "planBuild")
	service := project.Services["builder"]
	service.Build = nil
	project.Services["builder"] = service
	r.ConfigureProject(project)
	r.Flush(true)
	require.Equal(t, true, patch["deployServices"].(map[string]any)["plan"])
	require.NotContains(t, serviceRows(t, patch)["builder"], "planBuild")
	r.ConfigureProject(nil)
	r.Flush(true)
	require.Equal(t, true, patch["deployServices"].(map[string]any)["plan"])
}

// A service another one waits for to complete is marked oneShot, so a timeout reads as not completed.
func TestDeployServiceRowsMarkOneShot(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.ConfigureProject(&composetypes.Project{Name: "example", Services: composetypes.Services{
		"app": {Name: "app", DependsOn: composetypes.DependsOnConfig{"job": {Condition: composetypes.ServiceConditionCompletedSuccessfully, Required: true}}},
		"job": {Name: "job"},
	}})
	r.Phase("deploy")
	r.On(api.Resource{ID: "Container example-job-1", Status: api.Working, Text: api.StatusWaiting})
	r.ObserveUpFailure(errors.New("application not healthy after 1s"))
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Equal(t, true, rows["job"]["oneShot"])
	require.Equal(t, "timeout", rows["job"]["failure"])
	require.NotContains(t, rows["app"], "oneShot")
}

func TestDeployServiceHiddenBuildKeepsRootFlag(t *testing.T) {
	for _, count := range []int{65, 513} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			model := &composetypes.Project{Name: "example", Services: composetypes.Services{}}
			for i := 0; i < count; i++ {
				name := fmt.Sprintf("service-%03d", i)
				model.Services[name] = composetypes.ServiceConfig{Name: name, Image: "registry.example.com/app:1"}
			}
			hiddenName := fmt.Sprintf("service-%03d", count-1)
			hidden := model.Services[hiddenName]
			hidden.Build = &composetypes.BuildConfig{Context: "."}
			model.Services[hiddenName] = hidden
			var patch map[string]any
			reporter := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			reporter.ConfigureProject(model)
			reporter.Flush(true)
			require.Len(t, serviceRows(t, patch), 64)
			require.NotContains(t, serviceRows(t, patch), hiddenName)
			require.Equal(t, true, patch["deployServices"].(map[string]any)["builds"])
			hidden.Build = nil
			model.Services[hiddenName] = hidden
			reporter.ConfigureProject(model)
			reporter.Flush(true)
			require.NotContains(t, patch["deployServices"].(map[string]any), "builds")
		})
	}
}
