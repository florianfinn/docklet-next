// Source: docklet-next/issues/766
// Revision: 872e1e1c23ebb95887ac3a1fb7cb22e8eea3d116
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original primary-image outcome observation.

package projects

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	compose "github.com/compose-spec/compose-go/v2/types"
	project "github.com/florianfinn/docklet-next/types/project"
	"github.com/stretchr/testify/require"
	build "go.getarcane.app/builds/types"
	"io"
	"strings"
	"testing"
	"time"
)

// Docker 29.8.2 captured frames; only registry references are replaced with public examples.
// Keys are the evidence file names: "up-to-date" moved its tag to a newer digest, "newer" failed to unpack.
var capturedPullFrames = map[string]string{
	"present-single-1": `{"status":"Pulling from fixtures/registry-1.docker.io/library/busybox","id":"m49-old-amd64"}
{"status":"Digest: sha256:52f9cc06845a01c7fce2b9697698e2edaf30192ab55c0e2ed1271695dd899516"}
{"status":"Status: Image is up to date for registry.example.com/fixtures/registry-1.docker.io/library/busybox:m49-old-amd64"}
`,
	"up-to-date": `{"status":"Pulling from fixtures/registry-1.docker.io/library/busybox","id":"m49-multi-1"}
{"status":"Digest: sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec"}
{"status":"Status: Downloaded newer image for registry.example.com/fixtures/registry-1.docker.io/library/busybox:m49-multi-1"}
`,
	"multi-repeat": `{"status":"Pulling from fixtures/registry-1.docker.io/library/busybox","id":"m49-multi-1"}
{"status":"Digest: sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec"}
{"status":"Status: Image is up to date for registry.example.com/fixtures/registry-1.docker.io/library/busybox:m49-multi-1"}
`,
	"newer": `{"status":"Pulling from fixtures/registry-1.docker.io/library/busybox","id":"sha256-279b93ed4487cad22ab549f54a184788ceff616b149fa61b84adc3b62cfd440c"}
{"status":"Download complete","progressDetail":{"hidecounts":true},"id":"0eb00f890130"}
{"error":"failed to unpack image on snapshotter overlayfs: mismatched image rootfs and manifest layers","errorDetail":{"message":"failed to unpack image on snapshotter overlayfs: mismatched image rootfs and manifest layers"}}
`,
}

func TestImageOutcomeCapturedTrailers(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		fail       bool
	}{
		{"present-single-1", "current", false}, {"up-to-date", "pulled", false}, {"multi-repeat", "current", false}, {"newer", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var patch map[string]any
			r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			r.ConfigureProject(stageProject())
			err := r.ObservePrimaryImagePull("example/app:1", func() error {
				scanner := bufio.NewScanner(strings.NewReader(capturedPullFrames[tc.name]))
				for scanner.Scan() {
					r.ObservePull("example/app:1", scanner.Bytes())
				}
				r.Flush(true)
				require.NotContains(t, serviceRows(t, patch)["app"], "image", "no outcome before successful return")
				if tc.fail {
					return errors.New("pull failed")
				}
				return scanner.Err()
			})
			require.Equal(t, tc.fail, err != nil)
			r.Flush(true)
			if tc.want == "" {
				require.NotContains(t, serviceRows(t, patch)["app"], "image")
			} else {
				require.Equal(t, tc.want, serviceRows(t, patch)["app"]["image"])
			}
		})
	}
}
func TestImageOutcomeIntentPrecedenceAndIdentity(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	model := stageProject()
	svc := model.Services["worker"]
	svc.Image = "example/app:1"
	model.Services["worker"] = svc
	r.ConfigureProject(model)
	// A hook/volume pull of the same ref has no primary intent.
	r.ObservePull("example/app:1", []byte(`{"status":"Status: Downloaded newer image for example/app:1"}`))
	r.Flush(true)
	require.NotContains(t, serviceRows(t, patch)["worker"], "image")
	require.NoError(t, r.ObservePrimaryImagePull("example/app:1", func() error {
		r.ObservePull("example/app:1", []byte(`{"status":"Status: Downloaded newer image for example/app:1"}`))
		return nil
	}))
	r.ImageOutcome("app", "example/app:1", DeployImagePresent)
	r.Flush(true)
	for _, name := range []string{"app", "worker"} {
		require.Equal(t, "pulled", serviceRows(t, patch)[name]["image"])
	}
	r.ImageOutcome("app", "example/app:1", DeployImageBuilt)
	r.Flush(true)
	require.Equal(t, "build", serviceRows(t, patch)["app"]["image"])
	svc = model.Services["app"]
	svc.Image = "example/app:2"
	model.Services["app"] = svc
	r.ConfigureProject(model)
	r.Flush(true)
	require.NotContains(t, serviceRows(t, patch)["app"], "image")
	r.ImageOutcome("app", "example/app:2", DeployImageCurrent)
	r.ImageOutcome("app", "example/app:2", DeployImagePresent)
	r.Flush(true)
	require.Equal(t, "current", serviceRows(t, patch)["app"]["image"])
}
func TestImageOutcomePreparationCallSites(t *testing.T) {
	for _, policy := range []string{"missing", "never", "always"} {
		t.Run(policy, func(t *testing.T) {
			var patch map[string]any
			r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			model := &compose.Project{Name: "example", WorkingDir: t.TempDir(), Services: compose.Services{
				"builder":   {Name: "builder", Image: "example.com/local:1", Build: &compose.BuildConfig{Context: "."}},
				"consumer":  {Name: "consumer", Image: "example.com/local:1"},
				"cached":    {Name: "cached", Image: "example.com/cached:1", PullPolicy: policy},
				"dependent": {Name: "dependent", Image: "example.com/dependent:1", PullPolicy: "always", Volumes: []compose.ServiceVolumeConfig{{Type: compose.VolumeTypeImage, Source: "example.com/cached:1"}}},
			}}
			r.ConfigureProject(model)
			built := false
			err := NewCoordinator(project.ComposeCommands{}).(*composeCoordinatorInternal).PrepareImagesForDeploy(WithDeployReporter(t.Context(), r), "example", model, io.Discard, project.ComposeImageOperations{
				Exists: func(_ context.Context, ref string) (bool, error) { return built || ref != "example.com/local:1", nil },
				Pull: func(_ context.Context, ref string, _ io.Writer) error {
					if ref == "example.com/local:1" {
						return errors.New("not found")
					}
					r.ObservePull(ref, []byte(`{"status":"Status: Downloaded newer image for `+ref+`"}`))
					return nil
				},
				Build: func(context.Context, build.BuildRequest, io.Writer, string) error { built = true; return nil },
			}, "")
			require.NoError(t, err)
			r.Flush(true)
			require.Equal(t, "build", serviceRows(t, patch)["builder"]["image"])
			require.Equal(t, "sibling", serviceRows(t, patch)["consumer"]["image"])
			// The dependent's image-volume pull of example.com/cached:1 must credit neither service.
			want := map[string]string{"missing": "present", "never": "never", "always": "pulled"}[policy]
			require.Equal(t, want, serviceRows(t, patch)["cached"]["image"])
			require.Equal(t, "pulled", serviceRows(t, patch)["dependent"]["image"])
		})
	}
}

// A redeploy pre-pull credits the shared tag to builder and consumer. A rebuild during preparation means
// the consumer runs the sibling's output; a builder that reuses the pre-pulled image leaves it pulled.
func TestImageOutcomeSiblingAfterPrePull(t *testing.T) {
	for _, tc := range []struct {
		policy, builder, consumer string
	}{{"build", "build", "sibling"}, {"missing", "pulled", "pulled"}} {
		t.Run(tc.policy, func(t *testing.T) {
			var patch map[string]any
			r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
			model := &compose.Project{Name: "example", WorkingDir: t.TempDir(), Services: compose.Services{
				"builder":  {Name: "builder", Image: "registry.example.com/app:dev", PullPolicy: tc.policy, Build: &compose.BuildConfig{Context: "."}},
				"consumer": {Name: "consumer", Image: "registry.example.com/app:dev"},
			}}
			r.ConfigureProject(model)
			require.NoError(t, r.ObservePrimaryImagePull("registry.example.com/app:dev", func() error {
				r.ObservePull("registry.example.com/app:dev", []byte(`{"status":"Status: Downloaded newer image for registry.example.com/app:dev"}`))
				return nil
			}))
			builds := 0
			err := NewCoordinator(project.ComposeCommands{}).(*composeCoordinatorInternal).PrepareImagesForDeploy(WithDeployReporter(t.Context(), r), "example", model, io.Discard, project.ComposeImageOperations{
				Exists: func(context.Context, string) (bool, error) { return true, nil },
				Pull:   func(context.Context, string, io.Writer) error { return errors.New("unexpected pull") },
				Build:  func(context.Context, build.BuildRequest, io.Writer, string) error { builds++; return nil },
			}, "")
			require.NoError(t, err)
			require.Equal(t, tc.policy == "build", builds == 1)
			r.Flush(true)
			require.Equal(t, tc.builder, serviceRows(t, patch)["builder"]["image"])
			require.Equal(t, tc.consumer, serviceRows(t, patch)["consumer"]["image"])
		})
	}
}

func TestImageOutcomeDependentCallSite(t *testing.T) {
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	model := stageProject()
	r.ConfigureProject(model)
	ctx := WithDeployReporter(t.Context(), r)
	c := NewCoordinator(project.ComposeCommands{}).(*composeCoordinatorInternal)
	ops := project.ComposeImageOperations{Exists: func(context.Context, string) (bool, error) { return true, nil }, Pull: func(_ context.Context, ref string, _ io.Writer) error {
		r.ObservePull(ref, []byte(`{"status":"Status: Downloaded newer image for example/app:1"}`))
		return nil
	}}
	require.NoError(t, c.ensureDeployServiceImageReadyInternal(ctx, "example", model, "worker", model.Services["worker"], "example/app:1", false, DeployImageDecision{PullAlways: true}, io.Discard, ops))
	r.Flush(true)
	require.NotContains(t, serviceRows(t, patch)["app"], "image", "hook/volume reference must not credit another service")
}

func TestImageOutcomeSuccessfulTerminationRequired(t *testing.T) {
	for _, failure := range []error{errors.New("failed after trailer"), context.Canceled} {
		var patch map[string]any
		r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
		r.ConfigureProject(stageProject())
		require.ErrorIs(t, r.ObservePrimaryImagePull("example/app:1", func() error {
			r.ObservePull("example/app:1", []byte(`{"status":"Status: Downloaded newer image for example/app:1"}`))
			return failure
		}), failure)
		r.Flush(true)
		require.NotContains(t, serviceRows(t, patch)["app"], "image")
	}
	for _, status := range []string{"unknown", ""} {
		var patch map[string]any
		r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
		r.ConfigureProject(stageProject())
		require.NoError(t, r.ObservePrimaryImagePull("example/app:1", func() error { r.ObservePull("example/app:1", deployFrame("", status, "")); return nil }))
		r.Flush(true)
		require.NotContains(t, serviceRows(t, patch)["app"], "image")
	}
}

// An update's pin pull (before or after the Compose model is configured) credits the updated row; the
// forced never preparation of the file tag afterwards neither replaces it nor credits the row.
func TestImageOutcomeUpdatePinPull(t *testing.T) {
	const pin = "example/app@sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, configuredFirst := range []bool{true, false} {
		for trailer, want := range map[string]string{"Downloaded newer image for ": "pulled", "Image is up to date for ": "current"} {
			t.Run(fmt.Sprint(want, "/configuredFirst=", configuredFirst), func(t *testing.T) {
				var patch map[string]any
				r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
				model := stageProject()
				svc := model.Services["app"]
				svc.Image = "example/app:1"
				model.Services["app"] = svc
				if configuredFirst {
					r.ConfigureProject(model)
				}
				r.BindImage("app", pin)
				require.NoError(t, r.ObservePrimaryImagePull(pin, func() error {
					r.ObservePull(pin, []byte(`{"status":"Status: `+trailer+pin+`"}`))
					return nil
				}))
				if !configuredFirst {
					r.ConfigureProject(model)
				}
				r.ImageOutcome("app", "example/app:1", DeployImageNever)
				r.Flush(true)
				require.Equal(t, want, serviceRows(t, patch)["app"]["image"])
			})
		}
	}
}

// Two different pins never share an outcome: each pull's trailer credits only its own service.
func TestImageOutcomeDistinctPins(t *testing.T) {
	pinA := "example/app@sha256:" + strings.Repeat("a", 64)
	pinB := "example/app@sha256:" + strings.Repeat("b", 64)
	var patch map[string]any
	r := NewDeployReporter(func(string, bool) {}, func(p map[string]any) { patch = p }, time.Now)
	r.ConfigureProject(stageProject())
	r.BindImage("app", pinA)
	r.BindImage("worker", pinB)
	for pin, trailer := range map[string]string{pinA: "Image is up to date for ", pinB: "Downloaded newer image for "} {
		require.NoError(t, r.ObservePrimaryImagePull(pin, func() error {
			r.ObservePull(pin, []byte(`{"status":"Status: `+trailer+pin+`"}`))
			return nil
		}))
	}
	r.ImageOutcome("worker", pinA, DeployImagePresent)
	r.Flush(true)
	rows := serviceRows(t, patch)
	require.Equal(t, "current", rows["app"]["image"])
	require.Equal(t, "pulled", rows["worker"]["image"])
}
