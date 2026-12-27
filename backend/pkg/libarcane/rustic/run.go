// Source: getarcaneapp/arcane/backend/pkg/libarcane/rustic/run.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; M12 persisted volume lifecycle and legacy restore cut.

package rustic

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/timeouts"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/volumehelper"
)

// Run executes one Rustic command in an ephemeral container built from
// DefaultImage and returns its trimmed stdout. It is the single Rustic
// invocation contract, shared by the backup engine and the detached recovery
// helper; the image must already be present. The standard RUSTIC_* variables
// are appended to environment, and networkMode is applied verbatim ("" keeps
// the default network). Every run mounts the shared CacheVolume. Passwords travel
// as files copied into the created container: everybody with read access to the
// Docker API sees its environment and arguments. A command that exits with a code
// returns its output together with the error.
func Run(ctx context.Context, dockerClient *client.Client, password string, command, environment []string, mounts []mount.Mount, networkMode container.NetworkMode) (string, error) {
	if _, err := dockerClient.VolumeCreate(ctx, client.VolumeCreateOptions{Name: CacheVolume, Labels: volumehelper.Labels()}); err != nil {
		return "", fmt.Errorf("failed to provision Rustic cache volume: %w", err)
	}
	env := append([]string{}, environment...)
	env = append(env,
		"RUSTIC_PASSWORD_FILE=/"+keyFilesDir+"/"+currentKeyFile,
		"RUSTIC_NO_PROGRESS=true",
		"RUSTIC_LOG_LEVEL="+logLevel(command),
		"RUSTIC_CACHE_DIR=/cache",
	)
	command, secrets := secretFiles(password, command)
	allMounts := append([]mount.Mount{}, mounts...)
	allMounts = append(allMounts, mount.Mount{Type: mount.TypeVolume, Source: CacheVolume, Target: "/cache"})
	hostConfig := volumehelper.HostConfig(Image(ctx), nil, allMounts)
	hostConfig.AutoRemove = false
	hostConfig.NetworkMode = networkMode
	if witness, ok := ctx.Value(beforeCreateKey{}).(func(context.Context) error); ok && witness != nil {
		if err := witness(ctx); err != nil {
			return "", err
		}
	}
	created, err := dockerClient.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image:  Image(ctx),
			Cmd:    command,
			Env:    env,
			Labels: OperationLabels(ctx),
		},
		HostConfig: hostConfig,
	})
	if err != nil {
		return "", fmt.Errorf("failed to create Rustic container: %w", err)
	}
	defer func() {
		// Keep caller locks and stopped consumers protected until removal is confirmed.
		// Request cancellation cannot prove that Rustic has stopped writing.
		cleanupCtx := context.WithoutCancel(ctx)
		for {
			attemptCtx, cancel := context.WithTimeout(cleanupCtx, timeouts.DefaultDockerAPI)
			_, containerRemoveErr := dockerClient.ContainerRemove(attemptCtx, created.ID, volumehelper.RemoveOptions())
			cancel()
			if containerRemoveErr == nil || cerrdefs.IsNotFound(containerRemoveErr) {
				inspectCtx, inspectCancel := context.WithTimeout(cleanupCtx, timeouts.DefaultDockerAPI)
				_, inspectErr := dockerClient.ContainerInspect(inspectCtx, created.ID, client.ContainerInspectOptions{})
				inspectCancel()
				if cerrdefs.IsNotFound(inspectErr) {
					return
				}
				containerRemoveErr = inspectErr
			}
			slog.WarnContext(cleanupCtx, "failed to remove Rustic container, retrying", "containerId", created.ID, "error", containerRemoveErr)
			time.Sleep(5 * time.Second)
		}
	}()
	if err := copySecrets(ctx, dockerClient, created.ID, secrets); err != nil {
		return "", fmt.Errorf("failed to provide the Rustic password: %w", err)
	}
	if _, containerStartErr := dockerClient.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); containerStartErr != nil {
		return "", fmt.Errorf("failed to start Rustic container: %w", containerStartErr)
	}
	wait := dockerClient.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	var status container.WaitResponse
	select {
	case operationErr := <-wait.Error:
		if operationErr != nil {
			return "", fmt.Errorf("failed to wait for Rustic container: %w", operationErr)
		}
	case status = <-wait.Result:
	}
	logs, err := dockerClient.ContainerLogs(ctx, created.ID, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return "", fmt.Errorf("failed to read Rustic output: %w", err)
	}
	defer func() { _ = logs.Close() }()
	var stdout, stderr string
	if limited, _ := ctx.Value(volumeOutputKey{}).(bool); limited {
		stdout, stderr, err = readVolumeOutput(logs, len(command) > 0 && (command[0] == "ls" || command[0] == "snapshots"))
		if err != nil {
			return "", err
		}
	} else {
		var output, diagnostics bytes.Buffer
		if _, err := stdcopy.StdCopy(&output, &diagnostics, logs); err != nil {
			return "", fmt.Errorf("failed to decode Rustic output: %w", err)
		}
		stdout, stderr = output.String(), diagnostics.String()
	}
	if status.StatusCode != 0 {
		message := cmp.Or(strings.TrimSpace(stderr), strings.TrimSpace(stdout))
		if limited, _ := ctx.Value(volumeOutputKey{}).(bool); limited {
			return strings.TrimSpace(stdout), &CommandError{ExitCode: status.StatusCode, Diagnostic: message}
		}
		return "", fmt.Errorf("rustic exited with code %d: %s", status.StatusCode, message)
	}
	return strings.TrimSpace(stdout), nil
}
