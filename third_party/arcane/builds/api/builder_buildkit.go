// Source: getarcaneapp/kit/builds/api/builder_buildkit.go
// Revision: 83d91f19f60b2967cc85c46161c98203e80e4989
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Backports e85f62a (context mounted as is) and 17994ed (network, hosts, shm and ulimits); a staged Dockerfile keeps its own ignore file; host-gateway resolved from the worker.

package api

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	buildkit "github.com/moby/buildkit/client"
	"github.com/tonistiigi/fsutil"
	kit "go.getarcane.app/kit/pkg"

	dockerutils "go.getarcane.app/builds/pkg/docker"
	"go.getarcane.app/builds/types"
)

// parseBuildkitCacheEntriesInternal parses --cache-from/--cache-to style values.
// A value without "=" is shorthand for a registry cache ref; otherwise it is a
// CSV list of key=value attributes, so quoted fields may contain commas.
func parseBuildkitCacheEntriesInternal(values []string) ([]buildkit.CacheOptionsEntry, error) {
	entries := make([]buildkit.CacheOptionsEntry, 0, len(values))

	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}

		if !strings.Contains(raw, "=") {
			entries = append(entries, buildkit.CacheOptionsEntry{
				Type:  "registry",
				Attrs: map[string]string{"ref": raw},
			})
			continue
		}

		fields, err := csv.NewReader(strings.NewReader(raw)).Read()
		if err != nil {
			return nil, fmt.Errorf("invalid cache entry %q: %w", raw, err)
		}

		entry := buildkit.CacheOptionsEntry{Attrs: map[string]string{}}
		for _, field := range fields {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}

			key, value, ok := strings.Cut(field, "=")
			key = strings.TrimSpace(key)
			if !ok || key == "" {
				return nil, fmt.Errorf("invalid cache entry %q: field %q is not key=value", raw, field)
			}
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}

			if key == "type" {
				entry.Type = value
				continue
			}

			entry.Attrs[key] = value
		}

		if entry.Type == "" {
			entry.Type = "registry"
		}
		entries = append(entries, entry)
	}

	if len(entries) == 0 {
		return nil, nil
	}

	return entries, nil
}

func (b *Service) buildSolveOptInternal(ctx context.Context, req types.BuildRequest, providerName string) (buildkit.SolveOpt, <-chan error, func(), error) {
	fsInput, err := prepareBuildFilesystemInputInternal(req)
	if err != nil {
		return buildkit.SolveOpt{}, nil, nil, err
	}

	if isolation := strings.ToLower(strings.TrimSpace(req.Isolation)); isolation != "" && isolation != "default" {
		return buildkit.SolveOpt{}, nil, nil, fmt.Errorf("unsupported build options for provider %s: isolation", providerName)
	}
	ulimits, err := parseUlimitsInternal(req.Ulimits)
	if err != nil {
		return buildkit.SolveOpt{}, nil, nil, err
	}

	cacheImports, err := parseBuildkitCacheEntriesInternal(req.CacheFrom)
	if err != nil {
		return buildkit.SolveOpt{}, nil, nil, err
	}
	cacheExports, err := parseBuildkitCacheEntriesInternal(req.CacheTo)
	if err != nil {
		return buildkit.SolveOpt{}, nil, nil, err
	}

	dockerfileDir, dockerfileFilename, cleanup, err := dockerfileMountInternal(fsInput)
	if err != nil {
		return buildkit.SolveOpt{}, nil, nil, err
	}

	frontendAttrs := map[string]string{
		"filename": dockerfileFilename,
	}
	if strings.TrimSpace(req.Target) != "" {
		frontendAttrs["target"] = strings.TrimSpace(req.Target)
	}
	if req.NoCache {
		frontendAttrs["no-cache"] = ""
	}
	if req.Pull {
		frontendAttrs["image-resolve-mode"] = "pull"
	}
	if len(req.Platforms) > 0 {
		frontendAttrs["platform"] = strings.Join(req.Platforms, ",")
	}
	networkMode := strings.ToLower(strings.TrimSpace(req.Network))
	if networkMode != "" && networkMode != "default" {
		frontendAttrs["force-network-mode"] = networkMode
	}
	if extraHosts := formatBuildkitExtraHostsInternal(req.ExtraHosts); extraHosts != "" {
		frontendAttrs["add-hosts"] = extraHosts
	}
	if req.ShmSize > 0 {
		frontendAttrs["shm-size"] = strconv.FormatInt(req.ShmSize, 10)
	}
	if len(ulimits) > 0 {
		formatted := make([]string, len(ulimits))
		for i, ulimit := range ulimits {
			formatted[i] = ulimit.String()
		}
		frontendAttrs["ulimit"] = strings.Join(formatted, ",")
	}
	for key, val := range req.BuildArgs {
		frontendAttrs["build-arg:"+key] = val
	}
	for key, val := range req.Labels {
		k := strings.TrimSpace(key)
		if k == "" {
			continue
		}
		frontendAttrs["label:"+k] = val
	}

	contextMount, err := fsutil.NewFS(fsInput.contextDir)
	if err != nil {
		cleanup()
		return buildkit.SolveOpt{}, nil, nil, fmt.Errorf("failed to prepare build context mount: %w", err)
	}
	dockerfileMount, err := fsutil.NewFS(dockerfileDir)
	if err != nil {
		cleanup()
		return buildkit.SolveOpt{}, nil, nil, fmt.Errorf("failed to prepare Dockerfile mount: %w", err)
	}

	entitlements := kit.TrimNonEmpty(req.Entitlements)
	if req.Privileged {
		entitlements = append(entitlements, "security.insecure")
	}
	if networkMode == "host" {
		entitlements = append(entitlements, "network.host")
	}

	solveOpt := buildkit.SolveOpt{
		Frontend:      "dockerfile.v0",
		FrontendAttrs: frontendAttrs,
		LocalMounts: map[string]fsutil.FS{
			"context":    contextMount,
			"dockerfile": dockerfileMount,
		},
		CacheImports:        cacheImports,
		CacheExports:        cacheExports,
		AllowedEntitlements: kit.Unique(entitlements),
	}

	var loadErrCh chan error
	exports := make([]buildkit.ExportEntry, 0, 2)
	if req.Push && providerName != "local" {
		exports = append(exports, buildkit.ExportEntry{
			Type: "image",
			Attrs: map[string]string{
				"name":           strings.Join(req.Tags, ","),
				"push":           "true",
				"oci-mediatypes": "true",
			},
		})
	}

	if providerName == "local" && (req.Load || req.Push) {
		exports = append(exports, buildkit.ExportEntry{
			Type:  "moby",
			Attrs: map[string]string{"name": strings.Join(req.Tags, ",")},
		})
	} else if req.Load {
		exportEntry, errCh, loadExportErr := b.buildLoadExportInternal(ctx, req.Tags)
		if loadExportErr != nil {
			cleanup()
			return buildkit.SolveOpt{}, nil, nil, loadExportErr
		}
		loadErrCh = errCh
		exports = append(exports, exportEntry)
	}

	if len(exports) > 0 {
		solveOpt.Exports = exports
	}

	return solveOpt, loadErrCh, cleanup, nil
}

// dockerfileMountInternal returns the directory and name of the Dockerfile. The context itself is mounted as
// is, so BuildKit applies its ignore file; only an inline or outside-context Dockerfile needs an own directory.
func dockerfileMountInternal(input buildFilesystemInput) (string, string, func(), error) {
	if input.dockerfileInline == "" && !input.dockerfileOutsideCtx {
		dockerfile := filepath.Join(input.contextDir, filepath.FromSlash(input.relDockerfile))
		return filepath.Dir(dockerfile), filepath.Base(dockerfile), func() {}, nil
	}
	dir, err := os.MkdirTemp("", "arcane-dockerfile-*")
	if err != nil {
		return "", "", nil, fmt.Errorf("failed to create temporary Dockerfile directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	name, err := stageDockerfileInternal(input, dir)
	if err == nil && input.fullDockerfilePath != "" {
		err = copyFileWithModeInternal(input.fullDockerfilePath+".dockerignore", filepath.Join(dir, name+".dockerignore"), 0o600)
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	}
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	return dir, name, cleanup, nil
}

func formatBuildkitExtraHostsInternal(raw []string) string {
	hosts := kit.TrimNonEmpty(raw)
	for i, entry := range hosts {
		if host, ip, ok := strings.Cut(entry, ":"); ok && !strings.Contains(entry, "=") {
			hosts[i] = host + "=" + ip
		}
	}
	return strings.Join(hosts, ",")
}

const (
	hostGatewayName  = "host-gateway"
	hostGatewayLabel = "org.mobyproject.buildkit.worker.moby.host-gateway-ip"
)

// resolveHostGatewayInternal replaces the name that only Docker knows with the address of its worker.
func resolveHostGatewayInternal(hosts string, workers func() ([]*buildkit.WorkerInfo, error)) (string, error) {
	entries := strings.Split(hosts, ",")
	address := ""
	for i, entry := range entries {
		host, ip, _ := strings.Cut(entry, "=")
		if ip != hostGatewayName {
			continue
		}
		if address == "" {
			listed, err := workers()
			if err != nil {
				return "", fmt.Errorf("failed to resolve host-gateway: %w", err)
			}
			for _, worker := range listed {
				address = kit.Ternary(address == "", worker.Labels[hostGatewayLabel], address)
			}
			if address == "" {
				return "", errors.New("the builder names no address for host-gateway")
			}
		}
		entries[i] = host + "=" + address
	}
	return strings.Join(entries, ","), nil
}

func (b *Service) buildLoadExportInternal(ctx context.Context, tags []string) (buildkit.ExportEntry, chan error, error) {
	if b.dockerClientProvider == nil {
		return buildkit.ExportEntry{}, nil, &types.BuildDockerServiceUnavailableError{}
	}

	dockerClient, err := b.dockerClientProvider.GetClient(ctx)
	if err != nil {
		return buildkit.ExportEntry{}, nil, fmt.Errorf("failed to connect to Docker: %w", err)
	}

	pr, pw := io.Pipe()
	loadErrCh := make(chan error, 1)
	go func() {
		defer func() { _ = pr.Close() }()
		loadResp, loadErr := dockerClient.ImageLoad(ctx, pr)
		if loadErr != nil {
			loadErrCh <- loadErr
			return
		}
		defer func() { _ = loadResp.Close() }()
		loadErrCh <- dockerutils.RenderJSONMessageStream(loadResp, io.Discard)
	}()

	exportAttrs := map[string]string{}
	if len(tags) > 0 {
		exportAttrs["name"] = strings.Join(tags, ",")
	}

	return buildkit.ExportEntry{
		Type:  "docker",
		Attrs: exportAttrs,
		Output: func(_ map[string]string) (io.WriteCloser, error) {
			return pw, nil
		},
	}, loadErrCh, nil
}
