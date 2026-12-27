// Source: docklet-next/docs/design/stack-authoring.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for the docker run commands that produced a wrong Compose file.

package system

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	dto "github.com/florianfinn/docklet-next/types/system"
)

func TestConvertDockerRunKeepsTheMeaning(t *testing.T) {
	for command, want := range map[string]map[string]any{
		"docker run --privileged=false nginx:1":          {"image": "nginx:1", "privileged": false},
		"docker run --privileged nginx:1":                {"image": "nginx:1", "privileged": true},
		"docker run -h web01 nginx:1":                    {"image": "nginx:1", "hostname": "web01"},
		"docker run --publish-all nginx:1 sh":            {"image": "nginx:1", "command": []any{"sh"}},
		"docker run -itp 80:80 nginx:1":                  {"image": "nginx:1", "ports": []any{"80:80"}, "stdin_open": true, "tty": true},
		"docker run --stop-timeout 30 nginx:1":           {"image": "nginx:1", "stop_grace_period": "30s"},
		"docker run nginx:1 sh -c 'echo $HOME'":          {"image": "nginx:1", "command": []any{"sh", "-c", "echo $$HOME"}},
		"docker run - nginx:1":                           {"image": "nginx:1"},
		"docker run --memory-swap 1g --name web nginx:1": {"image": "nginx:1", "container_name": "web"},
		"docker run --network lan --ip 192.0.2.10 --network-alias web nginx:1": {"image": "nginx:1",
			"networks": map[string]any{"lan": map[string]any{"ipv4_address": "192.0.2.10", "aliases": []any{"web"}}}},
		"docker run --net=container:vpn app:1":    {"image": "app:1", "network_mode": "container:vpn"},
		"docker run --net none app:1":             {"image": "app:1", "network_mode": "none"},
		"docker run -Pp 80:80 --net=host nginx:1": {"image": "nginx:1", "ports": []any{"80:80"}, "network_mode": "host"},
		"docker run --mount type=bind,source=/srv/data,target=/data,readonly nginx:1": {"image": "nginx:1",
			"volumes": []any{map[string]any{"type": "bind", "source": "/srv/data", "target": "/data", "read_only": true}}},
	} {
		t.Run(command, func(t *testing.T) {
			out, err := (&SystemHandler{}).ConvertDockerRun(t.Context(), &ConvertDockerRunInput{Body: dto.ConvertDockerRunRequest{DockerRunCommand: command}})
			require.NoError(t, err)
			var file struct{ Services map[string]map[string]any }
			require.NoError(t, yaml.Unmarshal([]byte(out.Body.DockerCompose), &file))
			require.Equal(t, want, file.Services[out.Body.ServiceName])
		})
	}
}

func TestConvertDockerRunNamesWhatItLeavesOut(t *testing.T) {
	out, err := (&SystemHandler{}).ConvertDockerRun(t.Context(), &ConvertDockerRunInput{Body: dto.ConvertDockerRunRequest{
		DockerRunCommand: "docker run -P --rm --pid host --tmpfs=/run/example --tmpfs /tmp --ip 192.0.2.10 --mount type=volume,target=/data,volume-driver=example nginx:1",
	}})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"--publish-all", "--rm", "--pid", "--tmpfs", "--ip, --network-alias", "--mount volume-driver"}, out.Body.IgnoredFlags)
	out, err = (&SystemHandler{}).ConvertDockerRun(t.Context(), &ConvertDockerRunInput{Body: dto.ConvertDockerRunRequest{DockerRunCommand: "docker run -d nginx:1"}})
	require.NoError(t, err)
	require.Empty(t, out.Body.IgnoredFlags)
}
