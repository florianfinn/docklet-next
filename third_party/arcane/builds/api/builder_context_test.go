// Source: getarcaneapp/kit/builds/api/builder_docker_test.go
// Revision: 17994ededc5092705734abf80f4e89a308430391
// Retrieved: 2026-12-27
// License: BSD-3-Clause
// Deviations: Selected upstream tests of the backported fixes with local names; own tests for ignore files, unreadable directories and host-gateway.

package api

import (
	"archive/tar"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildkit "github.com/moby/buildkit/client"
	dockerbuild "github.com/moby/moby/api/types/build"
	dockerclient "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.getarcane.app/builds/types"
)

func TestPrepareBuildContextInternal_AppliesDockerignoreWhenStaging(t *testing.T) {
	contextDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(contextDir, "secret"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, "secret", "key"), []byte("x"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(contextDir, "logs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, "logs", "a.log"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, "logs", "keep.log"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, "app.txt"), []byte("hello\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, ".dockerignore"), []byte("secret\nlogs\n!logs/keep.log\n"), 0o644))

	buildContextDir, _, cleanup, err := prepareBuildContextInternal(buildFilesystemInput{
		contextDir:           contextDir,
		relDockerfile:        ".arcane.inline.Dockerfile",
		dockerfileInline:     "FROM alpine:3.20\n",
		dockerfileOutsideCtx: true,
	})
	require.NoError(t, err)
	defer cleanup()

	for _, gone := range []string{"secret", "logs/a.log"} {
		_, statErr := os.Lstat(filepath.Join(buildContextDir, filepath.FromSlash(gone)))
		require.ErrorIs(t, statErr, os.ErrNotExist, gone)
	}
	for _, kept := range []string{"app.txt", "logs/keep.log", ".dockerignore", ".arcane.inline.Dockerfile"} {
		_, statErr := os.Lstat(filepath.Join(buildContextDir, filepath.FromSlash(kept)))
		require.NoError(t, statErr, kept)
	}
}

func TestBuildWithDockerInternal_KeepsStagedDockerfileWhenDockerignoreMatchesPattern(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	contextDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, ".dockerignore"), []byte("*.Dockerfile\nignored.txt\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, "app.txt"), []byte("hello\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, "ignored.txt"), []byte("secret\n"), 0o644))

	entriesCh := make(chan []string, 1)
	release := make(chan struct{})
	server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/session"):
			<-release
		case strings.HasSuffix(r.URL.Path, "/build"):
			var names []string
			tr := tar.NewReader(r.Body)
			for {
				hdr, err := tr.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				names = append(names, hdr.Name)
			}
			entriesCh <- names
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "{\"stream\":\"ok\\n\"}\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { close(release) })
	server.Start()

	dockerClient, err := dockerclient.New(
		dockerclient.WithHost("tcp://"+server.Listener.Addr().String()),
		dockerclient.WithAPIVersion("1.54"),
	)
	require.NoError(t, err)
	defer func() { _ = dockerClient.Close() }()

	service := &Service{dockerClientProvider: testDockerClientProvider{client: dockerClient}}
	_, err = service.buildWithDockerInternal(t.Context(), types.BuildRequest{
		ContextDir:       contextDir,
		DockerfileInline: "FROM alpine:3.20\nCOPY app.txt /app.txt\n",
		Tags:             []string{"example.com/app:test"},
		Load:             true,
	}, io.Discard)
	require.NoError(t, err)

	names := <-entriesCh
	assert.Contains(t, names, ".arcane.inline.Dockerfile")
	assert.Contains(t, names, "app.txt")
	assert.NotContains(t, names, "ignored.txt")
}

func TestPerformDockerBuildInternal_SucceedsWhenBuildFinishesBeforeSessionDial(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir())

	release := make(chan struct{})
	server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/session"):
			<-release
		case strings.HasSuffix(r.URL.Path, "/build"):
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "{\"stream\":\"cached build\\n\"}\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { close(release) })
	server.Start()

	dockerClient, err := dockerclient.New(
		dockerclient.WithHost("tcp://"+server.Listener.Addr().String()),
		dockerclient.WithAPIVersion("1.54"),
	)
	require.NoError(t, err)
	defer func() { _ = dockerClient.Close() }()

	service := &Service{}
	err = service.performDockerBuildInternal(
		t.Context(),
		dockerClient,
		strings.NewReader("build context"),
		dockerclient.ImageBuildOptions{Version: dockerbuild.BuilderBuildKit},
		io.Discard,
	)
	require.NoError(t, err)
}

func TestBuildSolveOptInternal_MountsContextDirectlyWithStagedDockerfile(t *testing.T) {
	contextDir := t.TempDir()
	b := &Service{}

	solveOpt, _, cleanup, err := b.buildSolveOptInternal(t.Context(), types.BuildRequest{
		ContextDir:       contextDir,
		DockerfileInline: "FROM alpine:3.20\n",
	}, "local")
	require.NoError(t, err)
	defer cleanup()

	// A file written after the mount is created is only visible through a
	// mount of the context itself, not of a copy.
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, "late.txt"), []byte("late\n"), 0o644))
	lateFile, err := solveOpt.LocalMounts["context"].Open("late.txt")
	require.NoError(t, err)
	require.NoError(t, lateFile.Close())

	var dockerfileEntries []string
	require.NoError(t, solveOpt.LocalMounts["dockerfile"].Walk(t.Context(), "", func(path string, _ fs.DirEntry, walkErr error) error {
		dockerfileEntries = append(dockerfileEntries, path)
		return walkErr
	}))
	assert.Equal(t, []string{".arcane.inline.Dockerfile"}, dockerfileEntries)
}

func TestBuildSolveOptInternal_ForwardsLocalBuildOptions(t *testing.T) {
	contextDir := createBuildContextWithDockerfileInternal(t)
	b := &Service{}

	solveOpt, _, cleanup, err := b.buildSolveOptInternal(t.Context(), types.BuildRequest{
		ContextDir: contextDir,
		Dockerfile: "Dockerfile",
		Tags:       []string{"example.com/app:test"},
		Load:       true,
		Network:    "host",
		ExtraHosts: []string{"registry.example.com:192.0.2.5", "ipv6.example.com:::1", "already=127.0.0.1"},
		ShmSize:    128 * 1024 * 1024,
		Ulimits:    map[string]string{"nofile": "1024:2048", "nproc": "512"},
	}, "local")
	require.NoError(t, err)
	defer cleanup()

	assert.Equal(t, "host", solveOpt.FrontendAttrs["force-network-mode"])
	assert.Equal(t, "registry.example.com=192.0.2.5,ipv6.example.com=::1,already=127.0.0.1", solveOpt.FrontendAttrs["add-hosts"])
	assert.Equal(t, "134217728", solveOpt.FrontendAttrs["shm-size"])
	assert.Equal(t, "nofile=1024:2048,nproc=512:512", solveOpt.FrontendAttrs["ulimit"])
	assert.Contains(t, solveOpt.AllowedEntitlements, "network.host")
}

func TestBuildSolveOptInternal_RejectsIsolation(t *testing.T) {
	contextDir := createBuildContextWithDockerfileInternal(t)
	b := &Service{}

	_, _, _, err := b.buildSolveOptInternal(t.Context(), types.BuildRequest{
		ContextDir: contextDir,
		Dockerfile: "Dockerfile",
		Isolation:  "process",
	}, "local")
	require.EqualError(t, err, "unsupported build options for provider local: isolation")
}

func contextWithIgnoreFiles(t *testing.T, dockerfile string) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, dockerfile)
	for name, content := range map[string]string{path: "FROM scratch\nCOPY . /\n", path + ".dockerignore": "omit\n", filepath.Join(dir, ".dockerignore"): "app\n", filepath.Join(dir, "app"): "needed", filepath.Join(dir, "omit"): "x"} {
		require.NoError(t, os.WriteFile(name, []byte(content), 0o600))
	}
	return dir, path
}

func archivedNames(t *testing.T, contextDir string, input buildFilesystemInput) []string {
	t.Helper()
	reader, err := createBuildContextInternal(contextDir, input)
	require.NoError(t, err)
	defer func() { _ = reader.Close() }()
	var names []string
	for archive := tar.NewReader(reader); ; {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return names
		}
		require.NoError(t, err)
		names = append(names, header.Name)
	}
}

func TestIgnoreFileOfTheDockerfileWins(t *testing.T) {
	dir, path := contextWithIgnoreFiles(t, "build.Dockerfile")
	outside := filepath.Join(t.TempDir(), "elsewhere.Dockerfile")
	for _, suffix := range []string{"", ".dockerignore"} {
		content, err := os.ReadFile(path + suffix)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(outside+suffix, content, 0o600))
	}
	for _, dockerfile := range []string{"build.Dockerfile", outside} {
		req := types.BuildRequest{ContextDir: dir, Dockerfile: dockerfile}
		input, _, err := prepareDockerBuildInputInternal(req)
		require.NoError(t, err)
		contextDir, _, cleanup, err := prepareBuildContextInternal(input.buildFilesystemInput)
		require.NoError(t, err)
		defer cleanup()
		names := archivedNames(t, contextDir, input.buildFilesystemInput)
		require.Contains(t, names, "app", dockerfile)
		require.NotContains(t, names, "omit", dockerfile)

		// BuildKit filters itself and looks for the ignore file beside the mounted Dockerfile.
		solveOpt, _, cleanupSolve, err := (&Service{}).buildSolveOptInternal(t.Context(), req, "local")
		require.NoError(t, err)
		defer cleanupSolve()
		ignore, err := solveOpt.LocalMounts["dockerfile"].Open(solveOpt.FrontendAttrs["filename"] + ".dockerignore")
		require.NoError(t, err, dockerfile)
		content, err := io.ReadAll(ignore)
		require.NoError(t, err)
		require.NoError(t, ignore.Close())
		require.Equal(t, "omit\n", string(content))
	}
}

func TestAnUnreadableIgnoredDirectoryDoesNotFailTheBuild(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	for _, ignore := range []string{"private\n", "private\n!private/kept\n"} {
		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "private"), 0o000))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".dockerignore"), []byte(ignore), 0o600))
		_, _, cleanup, err := prepareBuildContextInternal(buildFilesystemInput{contextDir: dir, relDockerfile: ".arcane.inline.Dockerfile", dockerfileInline: "FROM scratch\n", dockerfileOutsideCtx: true})
		require.NoError(t, err)
		cleanup()
	}
}

func TestHostGatewayIsResolvedOnce(t *testing.T) {
	asked := 0
	workers := func() ([]*buildkit.WorkerInfo, error) {
		asked++
		return []*buildkit.WorkerInfo{{}, {Labels: map[string]string{hostGatewayLabel: "192.0.2.1"}}}, nil
	}
	got, err := resolveHostGatewayInternal("a=host-gateway,b=192.0.2.9,host-gateway=192.0.2.8,c=host-gateway", workers)
	require.NoError(t, err)
	require.Equal(t, "a=192.0.2.1,b=192.0.2.9,host-gateway=192.0.2.8,c=192.0.2.1", got)
	require.Equal(t, 1, asked)
	_, err = resolveHostGatewayInternal("a=host-gateway", func() ([]*buildkit.WorkerInfo, error) { return nil, nil })
	require.ErrorContains(t, err, "host-gateway")
}

func TestHostGatewayReachesTheBuilderAsAnAddress(t *testing.T) {
	control, provider, _, req, service := newLifetimeBuild(t, nil, nil)
	close(control.solveRelease)
	req.Push, req.Load, req.ExtraHosts = false, true, []string{"gate:host-gateway"}
	session, err := provider.NewSession(t.Context(), req)
	require.NoError(t, err)
	_, err = service.buildWithBuildkitSessionInternal(t.Context(), req, io.Discard, "local", session)
	require.NoError(t, err)
	require.Equal(t, "gate=192.0.2.1", control.solveRequest().FrontendAttrs["add-hosts"])
}
