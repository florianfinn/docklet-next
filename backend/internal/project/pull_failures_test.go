// Source: docklet-next/docs/design/images-updates.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for a stack pull whose first image fails.

package project

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	usertypes "github.com/florianfinn/docklet-next/types/user"
)

func TestOneFailedPullDoesNotKeepTheOthersOld(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	stack := runtimeIdentityProject(t, svc, root, "stack", "stack", `services:
  a: {image: "registry.example.com/missing:1"}
  b: {image: "registry.example.com/fine:1"}
  c: {image: "registry.example.com/gone:1"}
  d: {image: "registry.example.com/window:1", pull_policy: daily}
  e: {image: "registry.example.com/local:1", pull_policy: never}
`)
	var pulled []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/images/create") {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		name := r.URL.Query().Get("fromImage")
		pulled = append(pulled, strings.TrimPrefix(name, "registry.example.com/"))
		if strings.Contains(name, "missing") || strings.Contains(name, "gone") {
			http.Error(w, `{"message":"synthetic failure of `+name+`"}`, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"status":"Pulled"}`))
	}))
	t.Cleanup(daemon.Close)
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, daemon)}
	svc.imageService = image.NewImageService(svc.db, svc.dockerService, nil, nil, nil, nil, nil, nil)
	svc.initChildren(nil, nil)

	err := svc.PullProjectImages(t.Context(), stack.ID, io.Discard, usertypes.Actor{}, nil)
	require.ErrorContains(t, err, "missing")
	require.ErrorContains(t, err, "gone")
	require.Equal(t, []string{"missing", "fine", "gone", "window"}, pulled)
}

func TestPullStopsAskingASilentRegistryAndReportsCancellation(t *testing.T) {
	svc, root := runtimeIdentityFixture(t)
	stack := runtimeIdentityProject(t, svc, root, "stack", "stack", `services:
  a: {image: "silent.example.com/a:1"}
  b: {image: "silent.example.com/b:1"}
  c: {image: "registry.example.com/c:1"}
  d: {image: "registry.example.com/d:1"}
`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var pulled []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/images/create") {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		name := r.URL.Query().Get("fromImage")
		pulled = append(pulled, name)
		if strings.HasPrefix(name, "silent") {
			time.Sleep(20 * time.Millisecond)
			http.Error(w, `{"message":"no answer"}`, http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"status":"Pulled"}`))
	}))
	t.Cleanup(daemon.Close)
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, daemon)}
	svc.imageService = image.NewImageService(svc.db, svc.dockerService, nil, nil, nil, nil, nil, nil)
	svc.initChildren(nil, nil)
	previous := slowPullFailure
	t.Cleanup(func() { slowPullFailure = previous })
	slowPullFailure = 10 * time.Millisecond
	err := svc.PullProjectImages(ctx, stack.ID, io.Discard, usertypes.Actor{}, nil)
	require.ErrorContains(t, err, "silent.example.com/b:1 was not pulled")
	require.Equal(t, []string{"silent.example.com/a", "registry.example.com/c", "registry.example.com/d"}, pulled)

	pulled = nil
	selected := func(*types.Project) []string {
		return []string{"registry.example.com/c:1", "registry.example.com/d:1"}
	}
	progress := writerFunc(func(p []byte) (int, error) { cancel(); return len(p), nil })
	require.ErrorIs(t, svc.pullProjectImages(ctx, stack.ID, progress, usertypes.Actor{}, nil, nil, selected), context.Canceled)
	require.Equal(t, []string{"registry.example.com/c"}, pulled)
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
