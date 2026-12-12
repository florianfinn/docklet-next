// Source: docklet-next/docs/design/images-updates.md
// Revision: 5a7a7ad39c1817a3d222bc84c0cf91d433d48f0d
// Retrieved: 2026-10-25
// License: Apache-2.0
// Deviations: Real Direct/Edge lifecycle execution, query and lost-ack receipt recovery; M21 selects a pattern tag. M21 #438: candidate scans and verified manifest binding.

package activity_test

import (
	"fmt"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/project"
	"github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/google/go-containerregistry/pkg/name"
	registryHTTP "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"io"
	"log"

	"context"
	"encoding/json"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/internal/testfixtures"
	"github.com/florianfinn/docklet-next/backend/internal/updater"
	policy "github.com/florianfinn/docklet-next/backend/internal/updater/children/policies"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/scheduler/runs"
	francistest "github.com/florianfinn/docklet-next/backend/pkg/utils/francis/testing"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/labstack/echo/v5"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/sys/crypto"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRuntimeImageActualDirectEdgeUpdateRestoreAndLostAck(t *testing.T) {
	for _, store := range []string{"classic", "containerd-index", "containerd-manifest"} {
		for _, isEdge := range []bool{false, true} {
			t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge]+"/"+store, func(t *testing.T) {
				testRuntimeImagePlatform(t, store, isEdge, "linux/amd64", false)
			})
		}
	}
}

func TestRuntimeARMPlatformCaptureBaselinePolicyRead(t *testing.T) {
	for _, store := range []string{"classic", "containerd-index"} {
		for _, requested := range []string{"linux/arm", "linux/arm/v7", "linux/arm64", "linux/arm64/v8"} {
			t.Run(store+"/"+requested, func(t *testing.T) { testRuntimeImagePlatform(t, store, false, requested, true) })
		}
	}
}
func testRuntimeImagePlatform(t *testing.T, store string, isEdge bool, requested string, baselineOnly bool, verifiedMode ...string) {
	arch, variant := "amd64", ""
	if strings.Contains(requested, "arm64") {
		arch, variant = "arm64", "v8"
	} else if strings.Contains(requested, "arm") {
		arch, variant = "arm", "v7"
	}
	if requested == "linux/arm/v7" || requested == "linux/arm64/v8" {
		variant = ""
	}

	f := newRemoteIntegration(t, isEdge)
	cli, e := client.New(client.WithHost(f.agent.http.server.URL), client.WithHTTPClient(f.agent.http.server.Client()), client.WithAPIVersion("1.49"))
	require.NoError(t, e)
	t.Cleanup(func() { _ = cli.Close() })
	f.agent.docker.Client = cli
	crypto.InitEncryption(&crypto.Config{Environment: "test", EncryptionKey: "synthetic-lifecycle-encryption-key-32bytes"})
	fw := francistest.New(t)
	gate := runs.NewAdmission(fw.Service(), t.Name())
	require.NoError(t, gate.Register(fw))
	francistest.Start(t, fw)
	f.agent.images.SetImageAdmission(gate, nil)
	oldID := "sha256:" + strings.Repeat("b", 64)
	newID := "sha256:" + strings.Repeat("e", 64)
	digest := "sha256:" + strings.Repeat("f", 64)
	if store != "classic" {
		newID = digest
	}
	oldNative := "sha256:" + strings.Repeat("c", 64)
	if store == "containerd-manifest" {
		oldID = oldNative
	}
	native := func(id string) string {
		if id == oldID {
			return oldNative
		}
		return id
	}
	expectedOnly := len(verifiedMode) > 0 && strings.HasPrefix(verifiedMode[0], "expected")
	verified := len(verifiedMode) > 0 && !expectedOnly
	repository := "registry.example.com/app"
	var candidateTag name.Tag
	var movedImage v1.Image
	if verified {
		server := httptest.NewServer(registryHTTP.New(registryHTTP.Logger(log.New(io.Discard, "", 0))))
		t.Cleanup(server.Close)
		repository = strings.TrimPrefix(server.URL, "http://") + "/app"
		makeImage := func(generation string) v1.Image {
			img, err := mutate.ConfigFile(empty.Image, &v1.ConfigFile{OS: "linux", Architecture: "amd64", Config: v1.Config{Labels: map[string]string{"generation": generation}}})
			require.NoError(t, err)
			return img
		}
		oldImage, nextImage := makeImage("old"), makeImage("next")
		movedImage = makeImage("moved")
		oldConfig, err := oldImage.ConfigName()
		require.NoError(t, err)
		oldManifest, err := oldImage.Digest()
		require.NoError(t, err)
		nextConfig, err := nextImage.ConfigName()
		require.NoError(t, err)
		nextManifest, err := nextImage.Digest()
		require.NoError(t, err)
		oldID, oldNative, newID, digest = oldConfig.String(), oldManifest.String(), nextConfig.String(), nextManifest.String()
		if store != "classic" {
			oldID = oldManifest.String()
			newID = nextManifest.String()
		}
		oldTag, err := name.NewTag(repository+":release-1.0.0", name.Insecure)
		require.NoError(t, err)
		candidateTag, err = name.NewTag(repository+":release-1.1.0", name.Insecure)
		require.NoError(t, err)
		require.NoError(t, remote.Write(oldTag, oldImage))
		require.NoError(t, remote.Write(candidateTag, nextImage))
		require.NoError(t, f.agent.db.Create(&registry.ContainerRegistry{URL: server.URL, Enabled: true, Insecure: true, RegistryType: "generic"}).Error)
		reg := registry.NewContainerRegistryService(f.agent.db, nil, nil, f.agent.settings, server.Client())
		events := event.NewEventService(f.agent.db, nil, server.Client())
		*f.agent.projects = *project.NewProjectService(f.agent.db, f.agent.settings, events, f.agent.images, f.agent.docker, nil, reg, &config.Config{ProjectsDirectory: f.agent.root}, nil, nil)
	}
	// A tag-pattern selection travels literally to the Engine create call.
	oldRef := repository + ":release-1.0.0"
	newRef := repository + ":release-1.1.0"
	tags := map[string]string{oldID: oldID, newID: newID, oldRef: oldID}
	reference := oldRef
	var mu sync.Mutex
	f.agent.http.setLabels(map[string]string{"com.docker.compose.project": "example_stack", "com.docker.compose.service": "app", "com.docker.compose.container-number": "1", "com.docker.compose.config-hash": "example-hash"})
	f.agent.http.onCall = func(w http.ResponseWriter, r *http.Request) bool {
		path := r.URL.Path
		if i := strings.Index(path[1:], "/"); i >= 0 {
			path = path[i+1:]
		}
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case path == "/info":
			_, _ = w.Write([]byte(`{"OSType":"linux","Architecture":"x86_64"}`))
			return true
		case strings.HasPrefix(path, "/images/") && strings.HasSuffix(path, "/json"):
			ref, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(path, "/images/"), "/json"))
			id, ok := tags[ref]
			if !ok {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"message":"not found"}`))
				return true
			}
			all := []string{}
			for tag, value := range tags {
				if value == id && !strings.HasPrefix(tag, "sha256:") {
					all = append(all, tag)
				}
			}
			if store != "classic" && r.URL.Query().Get("platform") != "" {
				id = native(id)
			}
			row := map[string]any{"Id": id, "Os": "linux", "Architecture": arch, "Variant": variant, "RepoTags": all, "Config": map[string]any{}}
			if store != "classic" {
				media := "application/vnd.oci.image.manifest.v1+json"
				if id == oldID && store == "containerd-index" {
					media = "application/vnd.oci.image.index.v1+json"
				}
				row["Descriptor"] = map[string]any{"digest": id, "mediaType": media}
			}
			_ = json.NewEncoder(w).Encode(row)
			return true
		case strings.HasPrefix(path, "/images/") && strings.HasSuffix(path, "/tag"):
			ref, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(path, "/images/"), "/tag"))
			target := r.URL.Query().Get("repo") + ":" + r.URL.Query().Get("tag")
			tags[target] = tags[ref]
			w.WriteHeader(201)
			return true
		case path == "/images/create":
			if verified {
				require.Equal(t, repository, r.URL.Query().Get("fromImage"))
				require.Equal(t, digest, r.URL.Query().Get("tag"), "the Engine pull must use the scanned manifest")
				if verifiedMode[0] == "stable" {
					require.NoError(t, remote.Write(candidateTag, movedImage))
				}
			}
			tags[repository+"@"+digest] = newID
			_, _ = w.Write([]byte(`{"status":"downloaded"}`))
			return true
		case strings.HasPrefix(path, "/images/") && r.Method == http.MethodDelete:
			ref, _ := url.PathUnescape(strings.TrimPrefix(path, "/images/"))
			delete(tags, ref)
			_, _ = w.Write([]byte(`[]`))
			return true
		case path == "/containers/create":
			f.agent.http.mu.Lock()
			body := f.agent.http.events[len(f.agent.http.events)-1].Body
			f.agent.http.mu.Unlock()
			var conf struct{ Image string }
			require.NoError(t, json.Unmarshal([]byte(body), &conf))
			reference = conf.Image
			f.agent.http.mu.Lock()
			if f.agent.http.activeID == runtimeReplacementContainerID {
				f.agent.http.composeContainer = false
				f.agent.http.activeID = ""
			}
			f.agent.http.mu.Unlock()
			return false
		case path == "/containers/json" && r.URL.Query().Get("filters") == "":
			f.agent.http.mu.Lock()
			present, running, id, labels := f.agent.http.composeContainer, f.agent.http.running, f.agent.http.activeID, f.agent.http.labels
			f.agent.http.mu.Unlock()
			rows := []any{}
			if present {
				state := "exited"
				if running {
					state = "running"
				}
				rows = append(rows, map[string]any{"Id": id, "Image": reference, "ImageID": tags[reference], "State": state, "Labels": labels})
			}
			_ = json.NewEncoder(w).Encode(rows)
			return true
		case path != "/containers/json" && strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/json"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/json")
			f.agent.http.mu.Lock()
			running, labels := f.agent.http.running, f.agent.http.labels
			f.agent.http.mu.Unlock()
			state := "exited"
			if running {
				state = "running"
			}
			row := map[string]any{"Id": id, "Name": "/example_stack-app-1", "Image": tags[reference], "Config": map[string]any{"Image": reference, "Labels": labels}, "State": map[string]any{"Status": state, "Running": running}, "NetworkSettings": map[string]any{"Networks": map[string]any{}}}
			if store != "classic" {
				row["ImageManifestDescriptor"] = map[string]any{"digest": native(tags[reference]), "mediaType": "application/vnd.oci.image.manifest.v1+json", "platform": map[string]any{"os": "linux", "architecture": arch, "variant": variant}}
			}
			_ = json.NewEncoder(w).Encode(row)
			return true
		}
		return false
	}
	target := activity.RuntimeTarget{Kind: "stack", ID: "example-project"}
	source := "name: example_stack\nservices:\n  app:\n    platform: " + requested + "\n    image: " + oldRef + "\n"
	// Frozen version selections model the explicit pattern policy used by the producer.
	source += "    labels:\n      com.getarcaneapp.arcane.updater.strategy: tag\n      com.getarcaneapp.arcane.updater.tag-pattern: 'release-(?P<version>.*)'\n"
	path := f.agent.project(target.ID, target.ID, source)
	if baselineOnly {
		owner, e := updater.NewUpdaterService(f.db, f.agent.settings, f.agent.docker, f.agent.projects, nil, nil, nil, f.agent.images, nil, f.hubActivity, &config.Config{}, nil, nil, nil)
		require.NoError(t, e)
		router := echo.New()
		api := runtimeImageAPI(router)
		updater.RegisterUpdater(api, owner, handlerutil.NewActivityAppContext(t.Context()))
		for _, endpoint := range []string{"/environments/0/updater/projects/" + target.ID + "/baseline", "/environments/0/updater/project/" + target.ID + "/restore-points"} {
			req := httptest.NewRequest(http.MethodGet, endpoint, http.NoBody)
			req = req.WithContext(context.WithValue(req.Context(), middleware.ContextKeyUserPermissions, &authz.PermissionSet{Sudo: true}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			require.Equal(t, 200, response.Code, response.Body.String())
			if strings.HasSuffix(endpoint, "/baseline") {
				var out struct{ Data dto.BaselineStatus }
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
				require.True(t, out.Data.Valid())
				require.False(t, out.Data.Available)
				// These three hashes bind temporary project paths/configuration. Validate
				// them above; substitute stable publishable binding values in the fixture.
				out.Data.TargetIdentity = strings.Repeat("a", 64)
				out.Data.SavedRevision = strings.Repeat("b", 64)
				out.Data.ObservedRevision = strings.Repeat("c", 64)
				testfixtures.Read(t, "baseline", out.Data)
			} else {
				var out struct{ Data []dto.RestorePoint }
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
				testfixtures.Read(t, "points", out.Data)
			}
		}
	}
	deploy := f.agent.command(activity.RuntimeDeployProject, target)
	deploy.Options.Deploy = &projectDTO.DeployOptions{PullPolicy: "never"}
	f.agent.run(deploy)
	baseline, err := f.agent.projects.ImageBaselineStatus(t.Context(), target.ID, f.store.RegistrationID)
	require.NoError(t, err, "baseline code=%s events=%s", imageDTO.Neutral(err, "unknown", 500).Problem.Code, f.agent.debugEvents())
	require.True(t, baseline.Available)
	if baselineOnly {
		owner, e := updater.NewUpdaterService(f.db, f.agent.settings, f.agent.docker, f.agent.projects, nil, nil, nil, f.agent.images, nil, f.hubActivity, &config.Config{}, nil, nil, nil)
		require.NoError(t, e)
		owner.ConfigureImagePolicies(nil, nil)
		router := echo.New()
		api := runtimeImageAPI(router)
		updater.RegisterUpdater(api, owner, handlerutil.NewActivityAppContext(t.Context()))
		req := httptest.NewRequest(http.MethodGet, "/environments/0/updater/policies/stack/"+target.ID, http.NoBody)
		req = req.WithContext(context.WithValue(req.Context(), middleware.ContextKeyUserPermissions, &authz.PermissionSet{Sudo: true}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, 200, response.Code, response.Body.String())
		var out struct{ Data dto.AutoUpdatePolicy }
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
		require.Equal(t, baseline.TargetIdentity, out.Data.TargetIdentity)
		require.Zero(t, out.Data.Revision)
		return
	}

	var row life.Baseline
	require.NoError(t, f.agent.db.First(&row, "target_id = ?", target.ID).Error)
	intent := &dto.LifecycleIntent{Request: dto.LifecycleRequest{ExpectedRevision: baseline.SavedRevision}, TargetIdentity: row.TargetIdentity, SavedRevision: baseline.SavedRevision, ObservedRevision: baseline.ObservedRevision, BaselineRevision: row.Revision, Selections: []dto.ImageSelection{{Service: "app", SourceReference: oldRef, Reference: newRef, Digest: digest, ImageID: newID, Platform: "linux/amd64", Kind: "version"}}}
	if verified {
		f.agent.projects.SetLifecycleChecker(func(context.Context, string) (*projectDTO.UpdateInfo, error) {
			return &projectDTO.UpdateInfo{ServiceUpdates: map[string]projectDTO.ServiceUpdateInfo{"app": {UpdateInfo: &imageDTO.UpdateInfo{HasUpdate: true, State: "version", LatestVersion: "1.1.0"}}}}, nil
		})
		request := dto.LifecycleRequest{Service: "app", ExpectedManifest: digest, ExpectedRevision: baseline.SavedRevision}
		meta, err := f.sender.Resolve(t.Context(), activityDTO.RuntimeTargetRequest{Registration: activityDTO.RuntimeExecutorIdentity{ManagerID: f.store.ManagerID, RegistrationID: f.store.RegistrationID, ExecutorGeneration: f.store.ExecutorGeneration}, Target: target, Lifecycle: &request})
		require.NoError(t, err)
		require.NotNil(t, meta.Lifecycle)
		intent = meta.Lifecycle
		require.Equal(t, request.ExpectedManifest, intent.Request.ExpectedManifest)
		if verifiedMode[0] == "moved" {
			require.NoError(t, remote.Write(candidateTag, movedImage))
		}
	}
	beforeEffects := len(runtimeEffectEvents(f.agent.http.snapshot()))
	run := func(op activity.RuntimeOperation, intent *dto.LifecycleIntent) activityDTO.RuntimeSnapshot {
		command := f.command(op, target)
		command.Options.Lifecycle = intent
		if op == activity.RuntimeUpdateProject && !verified {
			store := policy.Store{DB: f.db.DB}
			one, err := store.Policy(t.Context(), command.Store.EnvironmentID, command.Store.RegistrationID, target.ID)
			require.NoError(t, err)
			require.NoError(t, f.db.Exec("INSERT OR IGNORE INTO environments(id,name,api_url,enabled) VALUES(?,?,?,1)", command.Store.EnvironmentID, "Remote", "https://agent.example.com").Error)
			one.Mode, one.ActorID, one.TargetIdentity = "scheduled", command.Actor.ID, intent.TargetIdentity
			one.SetWindow(&dto.UpdateWindow{Kind: "daily", Time: "04:00"})
			require.NoError(t, store.SavePolicy(t.Context(), one, 0))
			one.Revision = 1
			child, fresh, err := store.PrepareChild(t.Context(), one, "example-policy-job")
			require.NoError(t, err)
			require.True(t, fresh)
			intent.Policy = &dto.PolicyBinding{PolicyID: one.ID, Revision: 1, JobRunID: child.JobRunID, ChildID: child.ID}
			if expectedOnly {
				manifest := digest
				if verifiedMode[0] == "expected-miss" {
					manifest = "sha256:" + strings.Repeat("a", 64)
				}
				intent.Policy.Expected = []dto.ExpectedCandidate{{Service: "app", Manifest: manifest}}
			}
			command.ProposedRunID, command.Key = child.ID, child.ID
		}
		admitted, err := f.hub.Admit(t.Context(), command)
		require.NoError(t, err)
		if intent.Policy != nil {
			require.NoError(t, f.db.Model(&policy.Policy{}).Where("id = ?", intent.Policy.PolicyID).Updates(map[string]any{"mode": "check", "window_kind": nil, "window_day": nil, "window_time": nil, "revision": 2}).Error)
		}
		ref := activity.RuntimeRunReference{Store: f.store, RunID: admitted.ActivityID}
		_, err = f.control.Start(t.Context(), ref, command.Options)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		require.NoError(t, f.control.WaitDispatch(ctx, ref.RunID))
		agent, err := f.agent.waitLocal(ref.RunID)
		require.NoError(t, err)
		if expectedOnly && verifiedMode[0] == "expected-miss" {
			require.Equal(t, activityDTO.StatusFailed, agent.Status)
			require.Equal(t, "update.minimum-age", agent.ImageLifecycle.Code)
			require.Equal(t, beforeEffects, len(runtimeEffectEvents(f.agent.http.snapshot())))
			return agent
		}
		if verified && verifiedMode[0] == "moved" {
			require.Equal(t, activityDTO.StatusFailed, agent.Status)
			require.NotNil(t, agent.ImageLifecycle)
			require.Equal(t, "update.candidate-changed", agent.ImageLifecycle.Code)
			require.Equal(t, beforeEffects, len(runtimeEffectEvents(f.agent.http.snapshot())), "moved tag must make zero mutating Engine requests")
			return agent
		}
		require.Equal(t, activityDTO.StatusSuccess, agent.Status, f.agent.debugEvents())
		out, err := f.control.Wait(ctx, ref, nil)
		require.NoError(t, err)
		require.Equal(t, activityDTO.StatusSuccess, out.Status)
		require.NotNil(t, out.ImageLifecycle)
		require.True(t, out.ImageLifecycle.Verified)
		before := f.executeCalls.Load()
		_, err = f.control.Start(ctx, ref, command.Options)
		require.NoError(t, err)
		require.NoError(t, f.control.WaitDispatch(ctx, ref.RunID))
		require.Equal(t, before, f.executeCalls.Load())
		return out
	}
	f.loseAck.Store(true)
	updated := run(activity.RuntimeUpdateProject, intent)
	if verified || expectedOnly {
		return
	}
	body, err := os.ReadFile(filepath.Join(path, "compose.yaml"))
	require.NoError(t, err)
	require.Contains(t, string(body), newRef)
	mu.Lock()
	require.Equal(t, newRef, reference, "the container is created from the selected literal tag")
	mu.Unlock()
	baseline, err = f.agent.projects.ImageBaselineStatus(t.Context(), target.ID, f.store.RegistrationID)
	require.NoError(t, err)
	meta, err := f.sender.Resolve(t.Context(), activityDTO.RuntimeTargetRequest{Registration: activityDTO.RuntimeExecutorIdentity{ManagerID: f.store.ManagerID, RegistrationID: f.store.RegistrationID, ExecutorGeneration: f.store.ExecutorGeneration}, Target: target, Lifecycle: &dto.LifecycleRequest{PointID: updated.ImageLifecycle.RestorePointID, ExpectedRevision: baseline.SavedRevision, ReplaceConfiguration: true}})
	require.NoError(t, err)
	require.NotNil(t, meta.Lifecycle)
	run(activity.RuntimeRestoreProject, meta.Lifecycle)
	body, err = os.ReadFile(filepath.Join(path, "compose.yaml"))
	require.NoError(t, err)
	require.Equal(t, source, string(body))
	mu.Lock()
	require.Equal(t, oldID, tags[oldRef])
	mu.Unlock()
	require.EqualValues(t, 2, f.executeCalls.Load())
}

func runtimeImageAPI(router *echo.Echo) huma.API {
	config := huma.DefaultConfig("test", "test")
	config.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", func(typ reflect.Type, hint string) string {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array {
			typ = typ.Elem()
		}
		// Generic responses (base.ApiResponse[T]) differ only in their type arguments, which the default namer drops.
		args := ""
		if i := strings.Index(typ.String(), "["); i >= 0 {
			args = typ.String()[i:]
		}
		return strings.NewReplacer("/", "_", ".", "_", "-", "_", "[", "_", "]", "_", "*", "_", ",", "_", " ", "_").Replace(typ.PkgPath()+args) + "_" + huma.DefaultSchemaNamer(typ, hint)
	})
	return humaecho.New(router, config)
}

func TestVerifiedServiceDirectEdgeMovedAndPinned(t *testing.T) {
	for _, edge := range []bool{false, true} {
		for _, mode := range []string{"moved", "stable"} {
			t.Run(fmt.Sprint(edge)+"/"+mode, func(t *testing.T) { testRuntimeImagePlatform(t, "classic", edge, "linux/amd64", false, mode) })
		}
	}
}

func TestExpectedManifestActualDirectEdge(t *testing.T) {
	for _, edge := range []bool{false, true} {
		for _, mode := range []string{"expected-match", "expected-miss"} {
			t.Run(fmt.Sprint(edge)+mode, func(t *testing.T) { testRuntimeImagePlatform(t, "classic", edge, "linux/amd64", false, mode) })
		}
	}
}
