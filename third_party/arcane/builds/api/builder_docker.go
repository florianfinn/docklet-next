// Source: getarcaneapp/kit/builds/api/builder_docker.go
// Revision: 83d91f19f60b2967cc85c46161c98203e80e4989
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Backports e85f62a, 7aa5d05, d4922b3, a878b2c, 2289dc6, 30c0ec6 and f0decec (context staging, ignore files, session end).

package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/containerd/platforms"
	"github.com/docker/go-units"
	"github.com/moby/buildkit/session"
	"github.com/moby/go-archive"
	dockerbuild "github.com/moby/moby/api/types/build"
	dockercontainer "github.com/moby/moby/api/types/container"
	dockerregistry "github.com/moby/moby/api/types/registry"
	dockerclient "github.com/moby/moby/client"
	"github.com/moby/patternmatcher"
	"github.com/moby/patternmatcher/ignorefile"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	kit "go.getarcane.app/kit/pkg"

	dockerutils "go.getarcane.app/builds/pkg/docker"
	"go.getarcane.app/builds/types"
)

type dockerBuildInput struct {
	buildFilesystemInput

	platform    string
	buildArgs   map[string]*string
	labels      map[string]string
	cacheFrom   []string
	noCache     bool
	pullParent  bool
	networkMode string
	isolation   string
	shmSize     int64
	ulimits     []*dockercontainer.Ulimit
	extraHosts  []string
}

type buildFilesystemInput struct {
	contextDir           string
	fullDockerfilePath   string
	relDockerfile        string
	dockerfileOutsideCtx bool
	dockerfileInline     string
}

func parseUlimitsInternal(values map[string]string) ([]*dockercontainer.Ulimit, error) {
	if len(values) == 0 {
		return nil, nil
	}

	out := make([]*dockercontainer.Ulimit, 0, len(values))
	for _, name := range slices.Sorted(maps.Keys(values)) {
		spec := strings.TrimSpace(name)
		raw := strings.TrimSpace(values[name])
		if spec == "" || raw == "" {
			continue
		}

		ulimit, err := units.ParseUlimit(spec + "=" + raw)
		if err != nil {
			return nil, fmt.Errorf("invalid ulimit %q: %w", spec+"="+raw, err)
		}
		out = append(out, ulimit)
	}

	if len(out) == 0 {
		return nil, nil
	}

	return out, nil
}

func prepareBuildFilesystemInputInternal(req types.BuildRequest) (buildFilesystemInput, error) {
	contextDir := filepath.Clean(req.ContextDir)
	if contextDir == "" {
		return buildFilesystemInput{}, &types.BuildContextDirRequiredError{}
	}

	if strings.TrimSpace(req.DockerfileInline) != "" {
		return buildFilesystemInput{
			contextDir:           contextDir,
			relDockerfile:        ".arcane.inline.Dockerfile",
			dockerfileOutsideCtx: true,
			dockerfileInline:     req.DockerfileInline,
		}, nil
	}

	dockerfilePath := strings.TrimSpace(req.Dockerfile)
	dockerfilePath = kit.Ternary(dockerfilePath == "", "Dockerfile", dockerfilePath)

	fullDockerfilePath := dockerfilePath
	if !filepath.IsAbs(dockerfilePath) {
		fullDockerfilePath = filepath.Join(contextDir, dockerfilePath)
	}

	relDockerfile, relErr := filepath.Rel(contextDir, fullDockerfilePath)
	dockerfileOutsideCtx := relErr != nil || !filepath.IsLocal(relDockerfile)
	if !dockerfileOutsideCtx {
		excluded, err := dockerfileExcludedByDockerignoreInternal(contextDir, relDockerfile)
		if err != nil {
			return buildFilesystemInput{}, err
		}
		dockerfileOutsideCtx = excluded
	}
	relDockerfile = kit.Ternary(
		dockerfileOutsideCtx,
		filepath.Base(fullDockerfilePath),
		filepath.ToSlash(relDockerfile),
	)

	return buildFilesystemInput{
		contextDir:           contextDir,
		fullDockerfilePath:   fullDockerfilePath,
		relDockerfile:        relDockerfile,
		dockerfileOutsideCtx: dockerfileOutsideCtx,
	}, nil
}

func prepareDockerBuildInputInternal(req types.BuildRequest) (dockerBuildInput, bool, error) {
	fsInput, err := prepareBuildFilesystemInputInternal(req)
	if err != nil {
		return dockerBuildInput{}, false, err
	}

	if len(req.Platforms) > 1 {
		return dockerBuildInput{}, true, &types.DockerBuildMultiPlatformUnsupportedError{}
	}

	platform := ""
	if len(req.Platforms) == 1 {
		platform = strings.TrimSpace(req.Platforms[0])
	}

	ulimits, err := parseUlimitsInternal(req.Ulimits)
	if err != nil {
		return dockerBuildInput{}, false, err
	}

	buildArgs := map[string]*string{}
	for key, val := range req.BuildArgs {
		buildArgs[key] = new(val)
	}

	labels := map[string]string{}
	for key, val := range req.Labels {
		k := strings.TrimSpace(key)
		if k == "" {
			continue
		}
		labels[k] = val
	}
	if len(labels) == 0 {
		labels = nil
	}

	cacheFrom := kit.TrimNonEmpty(req.CacheFrom)
	if len(cacheFrom) == 0 {
		cacheFrom = nil
	}

	extraHosts := kit.TrimNonEmpty(req.ExtraHosts)
	if len(extraHosts) == 0 {
		extraHosts = nil
	}

	return dockerBuildInput{
		buildFilesystemInput: fsInput,
		platform:             platform,
		buildArgs:            buildArgs,
		labels:               labels,
		cacheFrom:            cacheFrom,
		noCache:              req.NoCache,
		pullParent:           req.Pull,
		networkMode:          strings.TrimSpace(req.Network),
		isolation:            strings.TrimSpace(req.Isolation),
		shmSize:              req.ShmSize,
		ulimits:              ulimits,
		extraHosts:           extraHosts,
	}, false, nil
}

// createBuildContextInternal archives the directory of prepareBuildContextInternal. A staged copy is
// already filtered; its Dockerfile must not be filtered again.
func createBuildContextInternal(contextDir string, input buildFilesystemInput) (io.ReadCloser, error) {
	var excludes []string
	if contextDir == input.contextDir {
		var err error
		if excludes, err = readDockerignoreInternal(contextDir, input.fullDockerfilePath); err != nil {
			return nil, err
		}
	}
	return archive.TarWithOptions(contextDir, &archive.TarOptions{ExcludePatterns: excludes})
}

func copyFileWithModeInternal(src, dst string, mode os.FileMode) (copyErr error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); copyErr == nil && closeErr != nil {
			copyErr = closeErr
		}
	}()

	_, err = io.Copy(out, in)
	if err != nil {
		return err
	}

	return nil
}

// stagedDir remembers a directory whose source mode is applied after its content was copied.
type stagedDir struct {
	path string
	mode os.FileMode
}

// copyContextTreeInternal copies what the ignore patterns leave. Directories stay writable until the
// caller applies their modes.
func copyContextTreeInternal(srcRoot, dstRoot string, matcher *patternmatcher.PatternMatcher) ([]stagedDir, error) {
	var staged []stagedDir
	err := filepath.WalkDir(srcRoot, func(path string, d os.DirEntry, walkErr error) error {
		relPath, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return walkErr
		}

		excluded, err := matcher.MatchesOrParentMatches(filepath.ToSlash(relPath))
		if err != nil {
			return err
		}
		if excluded {
			// An exception pattern may still re-include something below an excluded directory.
			return kit.Ternary(d.IsDir() && !matcher.Exclusions(), fs.SkipDir, nil)
		}
		if walkErr != nil {
			return walkErr
		}

		targetPath := filepath.Join(dstRoot, relPath)
		info, err := d.Info()
		if err != nil {
			return err
		}

		// The parent of a re-included entry is excluded itself, so nothing recorded its mode.
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}
		if d.IsDir() {
			staged = append(staged, stagedDir{path: targetPath, mode: info.Mode()})
			return os.MkdirAll(targetPath, 0o700)
		}
		if d.Type()&os.ModeSymlink != 0 {
			linkTarget, readlinkErr := os.Readlink(path)
			if readlinkErr != nil {
				return readlinkErr
			}
			return os.Symlink(linkTarget, targetPath) //nolint:gosec // build context staging intentionally preserves symlinks from the user-selected source tree.
		}
		if !d.Type().IsRegular() {
			return nil // A FIFO would block the copy and a device could be read without limit.
		}

		return copyFileWithModeInternal(path, targetPath, info.Mode())
	})
	return staged, err
}

// prepareBuildContextInternal returns the directory to send as the classic build context. An inline or
// outside-context Dockerfile needs a filtered copy of the context with the Dockerfile added.
func prepareBuildContextInternal(input buildFilesystemInput) (string, string, func(), error) {
	if input.dockerfileInline == "" && !input.dockerfileOutsideCtx {
		return input.contextDir, input.relDockerfile, func() {}, nil
	}

	excludes, err := readDockerignoreInternal(input.contextDir, input.fullDockerfilePath)
	if err != nil {
		return "", "", nil, err
	}
	matcher, err := patternmatcher.New(excludes)
	if err != nil {
		return "", "", nil, fmt.Errorf("invalid .dockerignore: %w", err)
	}

	stagingDir, err := os.MkdirTemp("", "arcane-docker-build-*")
	if err != nil {
		return "", "", nil, fmt.Errorf("failed to create temporary build directory: %w", err)
	}

	var staged []stagedDir
	cleanup := func() {
		for _, dir := range staged {
			_ = os.Chmod(dir.path, 0o700)
		}
		_ = os.RemoveAll(stagingDir)
	}

	staged, err = copyContextTreeInternal(input.contextDir, stagingDir, matcher)
	if err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("failed to stage build context: %w", err)
	}
	dockerfile, err := stageDockerfileInternal(input, stagingDir)
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	for _, dir := range slices.Backward(staged) {
		if err := os.Chmod(dir.path, dir.mode); err != nil {
			cleanup()
			return "", "", nil, fmt.Errorf("failed to stage build context: %w", err)
		}
	}
	return stagingDir, dockerfile, cleanup, nil
}

// stageDockerfileInternal writes the inline Dockerfile, or a copy of the one outside the context, into
// dir and returns its name there.
func stageDockerfileInternal(input buildFilesystemInput, dir string) (string, error) {
	if input.dockerfileInline != "" {
		if err := os.WriteFile(filepath.Join(dir, input.relDockerfile), []byte(input.dockerfileInline), 0o600); err != nil {
			return "", fmt.Errorf("failed to stage inline Dockerfile: %w", err)
		}
		return input.relDockerfile, nil
	}

	const stagedDockerfile = ".arcane.external.Dockerfile"
	dockerfileInfo, err := os.Stat(input.fullDockerfilePath)
	if err != nil {
		return "", fmt.Errorf("failed to stat Dockerfile: %w", err)
	}
	if err := copyFileWithModeInternal(input.fullDockerfilePath, filepath.Join(dir, stagedDockerfile), dockerfileInfo.Mode()); err != nil {
		return "", fmt.Errorf("failed to stage Dockerfile: %w", err)
	}
	return stagedDockerfile, nil
}

func (b *Service) performDockerBuildInternal(
	ctx context.Context,
	dockerClient *dockerclient.Client,
	buildContext io.Reader,
	buildOpts dockerclient.ImageBuildOptions,
	progressWriter io.Writer,
) (retErr error) {
	buildSession, err := session.NewSession(ctx, "")
	if err != nil {
		return err
	}
	buildSession.Allow(b.newBuildkitAuthProviderInternal())
	buildOpts.SessionID = buildSession.ID()

	sessionCtx, cancelSession := context.WithCancel(ctx)
	sessionErrCh := make(chan error, 1)
	go func() {
		sessionErrCh <- buildSession.Run(sessionCtx, dockerutils.SessionDialer(dockerClient))
	}()
	defer func() {
		cancelSession()
		closeErr := buildSession.Close()
		sessionErr := <-sessionErrCh
		if errors.Is(sessionErr, context.Canceled) {
			sessionErr = nil
		}
		retErr = errors.Join(retErr, closeErr, sessionErr)
	}()

	resp, err := dockerClient.ImageBuild(ctx, buildContext, buildOpts)
	if err != nil {
		return err
	}

	return errors.Join(
		renderDockerBuildStreamInternal(ctx, resp.Body, progressWriter),
		resp.Body.Close(),
	)
}

func (b *Service) pushDockerImagesInternal(
	ctx context.Context,
	dockerClient *dockerclient.Client,
	tags []string,
	progressWriter io.Writer,
) error {
	if progressWriter == nil {
		progressWriter = io.Discard
	}
	for _, tag := range tags {
		if strings.TrimSpace(tag) == "" {
			continue
		}
		pushOptions := dockerclient.ImagePushOptions{}
		if b.registryAuthProvider != nil {
			authHeader, authErr := registryAuthHeaderForImageInternal(ctx, b.registryAuthProvider, tag)
			if authErr != nil {
				_, _ = fmt.Fprintln(progressWriter, "registry auth unavailable for "+tag)
			} else if authHeader != "" {
				pushOptions.RegistryAuth = authHeader
			}
		}
		pushResp, pushErr := dockerClient.ImagePush(ctx, tag, pushOptions)
		if pushErr != nil {
			return pushErr
		}
		if pushResp != nil {
			if err := dockerutils.RenderJSONMessageStream(pushResp, progressWriter); err != nil {
				_ = pushResp.Close()
				return err
			}
			_ = pushResp.Close()
		}
	}
	return nil
}

func buildDockerImageOptionsInternal(
	req types.BuildRequest,
	input dockerBuildInput,
	dockerfileForBuild string,
	authConfigs map[string]dockerregistry.AuthConfig,
) (dockerclient.ImageBuildOptions, error) {
	buildOpts := dockerclient.ImageBuildOptions{
		Version:     dockerbuild.BuilderBuildKit,
		Tags:        req.Tags,
		Dockerfile:  dockerfileForBuild,
		Remove:      true,
		ForceRemove: true,
		Target:      strings.TrimSpace(req.Target),
		BuildArgs:   input.buildArgs,
		Labels:      input.labels,
		CacheFrom:   input.cacheFrom,
		NoCache:     input.noCache,
		PullParent:  input.pullParent,
		NetworkMode: input.networkMode,
		Isolation:   dockercontainer.Isolation(input.isolation),
		ShmSize:     input.shmSize,
		Ulimits:     input.ulimits,
		ExtraHosts:  input.extraHosts,
		AuthConfigs: authConfigs,
	}
	if len(buildOpts.AuthConfigs) == 0 {
		buildOpts.AuthConfigs = nil
	}

	if input.platform != "" {
		platform, parseErr := platforms.Parse(input.platform)
		if parseErr != nil {
			return dockerclient.ImageBuildOptions{}, parseErr
		}
		buildOpts.Platforms = []ocispec.Platform{platform}
	}

	return buildOpts, nil
}

func (b *Service) buildWithDockerInternal(ctx context.Context, req types.BuildRequest, progressWriter io.Writer) (*types.BuildResult, error) {
	if b.dockerClientProvider == nil {
		return nil, &types.BuildDockerServiceUnavailableError{}
	}

	dockerClient, err := b.dockerClientProvider.GetClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Docker: %w", err)
	}

	input, _, err := prepareDockerBuildInputInternal(req)
	if err != nil {
		return nil, err
	}

	buildContextDir, dockerfileForBuild, cleanupBuildContext, err := prepareBuildContextInternal(input.buildFilesystemInput)
	if err != nil {
		return nil, err
	}
	defer cleanupBuildContext()

	buildContext, err := createBuildContextInternal(buildContextDir, input.buildFilesystemInput)
	if err != nil {
		return nil, fmt.Errorf("failed to create build context: %w", err)
	}
	defer func() { _ = buildContext.Close() }()

	var authConfigs map[string]dockerregistry.AuthConfig
	if b.registryAuthProvider != nil {
		loadedAuthConfigs, authErr := b.registryAuthProvider.GetAllRegistryAuthConfigs(ctx)
		if authErr != nil {
			if progressWriter != nil {
				_, _ = fmt.Fprintln(progressWriter, "registry auth unavailable for build")
			}
		} else {
			authConfigs = loadedAuthConfigs
		}
	}

	buildOpts, buildOptsErr := buildDockerImageOptionsInternal(req, input, dockerfileForBuild, authConfigs)
	if buildOptsErr != nil {
		return nil, buildOptsErr
	}

	err = b.performDockerBuildInternal(ctx, dockerClient, buildContext, buildOpts, progressWriter)
	if err != nil {
		return nil, err
	}

	if req.Push {
		err = b.pushDockerImagesInternal(ctx, dockerClient, req.Tags, progressWriter)
		if err != nil {
			return nil, err
		}
	}

	return &types.BuildResult{
		Provider: "local",
		Tags:     req.Tags,
	}, nil
}

// readDockerignoreInternal prefers <Dockerfile>.dockerignore, like docker build.
func readDockerignoreInternal(contextDir, dockerfile string) ([]string, error) {
	if dockerfile != "" {
		patterns, err := readIgnoreFileInternal(dockerfile + ".dockerignore")
		if !errors.Is(err, fs.ErrNotExist) {
			return patterns, err
		}
	}
	patterns, err := readIgnoreFileInternal(filepath.Join(contextDir, ".dockerignore"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return patterns, err
}

func readIgnoreFileInternal(name string) ([]string, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", filepath.Base(name), err)
	}
	defer func() { _ = file.Close() }()

	patterns, err := ignorefile.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", filepath.Base(name), err)
	}

	return patterns, nil
}

func dockerfileExcludedByDockerignoreInternal(contextDir, dockerfilePath string) (bool, error) {
	patterns, err := readDockerignoreInternal(contextDir, filepath.Join(contextDir, dockerfilePath))
	if err != nil {
		return false, err
	}
	if len(patterns) == 0 {
		return false, nil
	}

	matcher, err := patternmatcher.New(patterns)
	if err != nil {
		return false, fmt.Errorf("invalid .dockerignore: %w", err)
	}

	relDockerfile := filepath.ToSlash(filepath.Clean(dockerfilePath))
	if relDockerfile == "." || relDockerfile == "" {
		return false, nil
	}

	excluded, err := matcher.MatchesOrParentMatches(relDockerfile)
	if err != nil {
		return false, fmt.Errorf("failed to evaluate .dockerignore for Dockerfile: %w", err)
	}

	return excluded, nil
}
