// Source: getarcaneapp/arcane/backend/pkg/libarcane/edge/commands.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Container log download command (#379); functional cut: removed GitOps and saved Git repositories; functional cut: removed Swarm; functional cut: removed S3 backup destinations; functional cut: removed standalone build workshop; added the project tag update command used by the stack editor (#152); Storage preview, rename and backup import coverage; removed retained S3 upload; network membership commands; M12 backup foundation; notification and Auto Heal contracts and delivery for #296; M14 container and host operation contracts; M16 bind mounts and backup completion; M17 runtime history and personal preferences.; M63 #871 runtime preparation progress read; M26 #394 volume collection routes under _collection; optional-module foundation (#472).; proxy contract foundation (#473/#474).

package edge

import (
	"github.com/florianfinn/docklet-next/types/features"
	"github.com/florianfinn/docklet-next/types/vulnerability"
	"net/http"
	"strings"

	"github.com/samber/mo"
	kit "go.getarcane.app/kit/pkg"
)

var commandRoutes = withVulnerabilityRoutes([]commandRoute{
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/modules/proxy/certificate-check", CommandName: "proxy.certificate.check"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/modules/proxy/resolvers", CommandName: "proxy.resolver.create"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/modules/proxy/discover", CommandName: "proxy.discover"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/modules/proxy/inventory", CommandName: "proxy.inventory"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/modules/proxy/read", CommandName: "proxy.read"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/modules/proxy/apply", CommandName: "proxy.apply"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/modules/proxy/operations/{operationId}", CommandName: "proxy.operation"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/modules/proxy/fence", CommandName: "proxy.fence"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/modules/proxy/release", CommandName: "proxy.release"},

	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/modules/{module}/data", CommandName: "module.data.delete"},
	{Method: http.MethodGet, PathPattern: "/api/environments/0/history/sample", CommandName: "history.sample"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/updater/projects/{projectId}/check", CommandName: "updater.project.check"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/updater/projects/{projectId}/baseline", CommandName: "updater.project.baseline"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/updater/projects/{projectId}/update-eligibility", CommandName: "updater.project.eligibility"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/updater/{kind}/{targetId}/restore-points", CommandName: "updater.restore.list"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/updater/{kind}/{targetId}/restore-points/{pointId}", CommandName: "updater.restore.delete"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/updater/restore-points", CommandName: "updater.restore.host-list"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/updater/restore-points/{pointId}", CommandName: "updater.restore.host-delete"},
	{Method: http.MethodPost, PathPattern: "/api/environments/0/runtime-registration", CommandName: "runtime.register"},
	{Method: http.MethodPost, PathPattern: "/api/environments/0/runtime-target", CommandName: "runtime.resolve"},
	{Method: http.MethodGet, PathPattern: "/api/environments/0/runtime-target/progress/{key}", CommandName: "runtime.resolve_progress"},
	{Method: http.MethodPost, PathPattern: "/api/environments/0/runtime-runs", CommandName: "runtime.execute"},
	{Method: http.MethodGet, PathPattern: "/api/environments/0/runtime-runs/{runId}", CommandName: "runtime.query"},
	{Method: http.MethodPost, PathPattern: "/api/environments/0/runtime-runs/{runId}/cancel", CommandName: "runtime.cancel"},
	{Method: http.MethodPost, PathPattern: "/api/environments/0/runtime-runs/{runId}/skip-health-wait", CommandName: "runtime.skip_health_wait"},
	{Method: http.MethodPost, PathPattern: "/api/system/agent/restart", CommandName: "system.agent.restart"},
	{Method: http.MethodGet, PathPattern: "/api/health", CommandName: "system.health"},
	{Method: http.MethodHead, PathPattern: "/api/health", CommandName: "system.health"},
	{Method: http.MethodGet, PathPattern: "/api/app-version", CommandName: "system.version"},
	{Method: http.MethodPost, PathPattern: "/api/container-registries/sync", CommandName: "container_registry.sync"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/containers", CommandName: "container.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/containers/counts", CommandName: "container.counts"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/containers", CommandName: "container.create"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/containers/{containerId}", CommandName: "container.inspect"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/containers/{containerId}/edit-config", CommandName: "container.edit_config"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/containers/{containerId}/edit", CommandName: "container.edit"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/containers/{containerId}/start", CommandName: "container.start"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/containers/{containerId}/stop", CommandName: "container.stop"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/containers/{containerId}/restart", CommandName: "container.restart"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/containers/{containerId}/redeploy", CommandName: "container.redeploy"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/containers/{containerId}", CommandName: "container.delete"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/containers/{containerId}/update", CommandName: "container.update"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/containers/{containerId}/auto-update", CommandName: "container.auto_update.set"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/ports", CommandName: "port.list"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/images", CommandName: "image.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/images/counts", CommandName: "image.counts"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/images/{imageId}", CommandName: "image.inspect"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/images/{imageId}", CommandName: "image.delete"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/images/pull", CommandName: "image.pull"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/images/prune", CommandName: "image.prune"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/images/upload", CommandName: "image.upload"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/images/{name}/tag", CommandName: "image.tag"},

	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/uploads/{kind}", CommandName: "upload.session.create"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/uploads/{kind}/{uploadId}", CommandName: "upload.session.get"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/uploads/{kind}/{uploadId}", CommandName: "upload.session.delete"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/uploads/{kind}/{uploadId}/chunks/{index}", CommandName: "upload.session.chunk"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/image-updates/check", CommandName: "image_update.check"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/image-updates/check-local", CommandName: "image_update.check_local"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/image-updates/check/{imageId}", CommandName: "image_update.check_one"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/image-updates/check/{imageId}", CommandName: "image_update.check_one"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/image-updates/check-batch", CommandName: "image_update.check_batch"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/image-updates/check-all", CommandName: "image_update.check_all"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/image-updates/summary", CommandName: "image_update.summary"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/image-updates/by-refs", CommandName: "image_update.by_refs"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/activities", CommandName: "activity.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/activities/{activityId}", CommandName: "activity.inspect"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/activities/{activityId}/cancel", CommandName: "activity.cancel"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/activities/history", CommandName: "activity.history.clear"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects", CommandName: "project.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects/counts", CommandName: "project.counts"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/up", CommandName: "project.up"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/down", CommandName: "project.down"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects", CommandName: "project.create"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects/{projectId}", CommandName: "project.inspect"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects/{projectId}/compose", CommandName: "project.compose"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects/{projectId}/workspace", CommandName: "project.workspace.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects/{projectId}/runtime", CommandName: "project.runtime"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects/{projectId}/updates", CommandName: "project.updates"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects/{projectId}/workspace/file", CommandName: "project.workspace.read_file"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/projects/{projectId}/workspace/file/download", CommandName: "project.workspace.download"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/projects/{projectId}/workspace", CommandName: "project.workspace.update"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/projects/{projectId}/env-write", CommandName: "project.env_write"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/redeploy", CommandName: "project.redeploy"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/projects/{projectId}/destroy", CommandName: "project.destroy"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/projects/{projectId}", CommandName: "project.update"},
	{Method: http.MethodPatch, PathPattern: "/api/environments/{id}/projects/{projectId}/tags", CommandName: "project.tags.update"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/restart", CommandName: "project.restart"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/update-services", CommandName: "project.update_services"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/pull", CommandName: "project.pull"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/build", CommandName: "project.build"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/archive", CommandName: "project.archive"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/projects/{projectId}/unarchive", CommandName: "project.unarchive"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/_collection/counts", CommandName: "volume.counts"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes", CommandName: "volume.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/_collection/binds", CommandName: "volume.binds.list"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/_collection/binds/size", CommandName: "volume.binds.size"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/{volumeName}", CommandName: "volume.inspect"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes", CommandName: "volume.create"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/volumes/{volumeName}", CommandName: "volume.delete"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/{volumeName}/rename", CommandName: "volume.rename"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/_collection/prune", CommandName: "volume.prune.plan"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/_collection/prune", CommandName: "volume.prune"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/{volumeName}/usage", CommandName: "volume.usage"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/_collection/sizes", CommandName: "volume.sizes"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/{volumeName}/workspace", CommandName: "volume.workspace.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/{volumeName}/workspace/file", CommandName: "volume.workspace.read_file"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/{volumeName}/workspace/file/download", CommandName: "volume.workspace.download"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/volumes/{volumeName}/workspace", CommandName: "volume.workspace.update"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/backups/overview", CommandName: "volume.backup.overview"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/backups/repository", CommandName: "volume.backup.repository.get"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/backups/repository/check", CommandName: "volume.backup.repository.check"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/volumes/backups/targets", CommandName: "volume.backup.targets.sync"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/backups/targets/probe", CommandName: "volume.backup.target.probe"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/backups/targets/{targetId}/test", CommandName: "volume.backup.targets.test"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/backups/targets/{targetId}/references", CommandName: "volume.backup.targets.references"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/backups/targets/local/recovery-key", CommandName: "volume.backup.targets.key.get"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/volumes/backups/targets/local/recovery-key", CommandName: "volume.backup.targets.key.attach"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/{volumeName}/backups", CommandName: "volume.backup.list"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/{volumeName}/backups", CommandName: "volume.backup.create"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/{volumeName}/backups/{backupId}/restore", CommandName: "volume.backup.restore"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/{volumeName}/backups/{backupId}/restore-files", CommandName: "volume.backup.restore_files"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/volumes/backups/{backupId}", CommandName: "volume.backup.delete"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/backups/{backupId}/download", CommandName: "volume.backup.download"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/{volumeName}/backup-policy", CommandName: "volume.backup_policy.get"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/volumes/{volumeName}/backup-policy", CommandName: "volume.backup_policy.update"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/backups/{backupId}/has-path", CommandName: "volume.backup.has_path"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/backups/{backupId}/files", CommandName: "volume.backup.files"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/volumes/backups/{backupId}/files/browse", CommandName: "volume.backup.files_browse"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/volumes/{volumeName}/backups/upload", CommandName: "volume.backup.import"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/networks", CommandName: "network.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/networks/counts", CommandName: "network.counts"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/networks", CommandName: "network.create"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/networks/{networkId}", CommandName: "network.inspect"},
	{Method: http.MethodDelete, PathPattern: "/api/environments/{id}/networks/{networkId}", CommandName: "network.delete"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/networks/prune", CommandName: "network.prune"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/networks/{networkId}/connect", CommandName: "network.connect"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/networks/{networkId}/disconnect", CommandName: "network.disconnect"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/networks/topology", CommandName: "network.topology"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/templates/variables", CommandName: "template.variables.get"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/templates/variables", CommandName: "template.variables.update"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/settings/public", CommandName: "settings.public.get"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/settings", CommandName: "settings.get"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/settings", CommandName: "settings.update"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/job-schedules", CommandName: "job_schedule.list"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/job-schedules", CommandName: "job_schedule.upsert"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/jobs", CommandName: "job.list"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/jobs/{jobId}/run", CommandName: "job.run"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/jobs/{jobId}/runs", CommandName: "job.run.list"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/jobs/{jobId}/runs/{runId}", CommandName: "job.run.inspect"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/jobs/{jobId}/runs/{runId}/retry", CommandName: "job.run.retry"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/jobs/{jobId}/runs/{runId}/cancel", CommandName: "job.run.cancel"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/jobs/{jobId}/runs/{runId}/resolve", CommandName: "job.run.resolve"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/jobs/{jobId}/runs/{runId}/ack", CommandName: "job.run.ack"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/jobs/{jobId}/restart", CommandName: "job.worker.restart"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/auto-heal", CommandName: "auto_heal.settings.get"},
	{Method: http.MethodPut, PathPattern: "/api/environments/{id}/auto-heal", CommandName: "auto_heal.settings.update"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/dashboard", CommandName: "dashboard.snapshot"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/dashboard/action-items", CommandName: "dashboard.action_items"},

	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/updater/run", CommandName: "updater.run"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/updater/status", CommandName: "updater.status"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/updater/history", CommandName: "updater.history"},

	{Method: http.MethodHead, PathPattern: "/api/environments/{id}/system/health", CommandName: "system.health"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/system/docker/info", CommandName: "system.docker_info"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/system/prune", CommandName: "system.prune"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/system/containers/start-all", CommandName: "system.containers.start_all"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/system/containers/start-stopped", CommandName: "system.containers.start_stopped"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/system/containers/stop-all", CommandName: "system.containers.stop_all"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/system/convert", CommandName: "system.convert"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/system/upgrade/check", CommandName: "system.upgrade.check"},
	{Method: http.MethodPost, PathPattern: "/api/environments/{id}/system/upgrade", CommandName: "system.upgrade.run"},
	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/diagnostics/actors", CommandName: "diagnostics.actors"},

	{Method: http.MethodGet, PathPattern: "/api/environments/{id}/containers/{containerId}/logs/download", CommandName: "container.logs.download"},

	{PathPattern: "/api/environments/{id}/ws/projects/{projectId}/logs", CommandName: "project.logs.stream", Stream: true},
	{PathPattern: "/api/environments/{id}/ws/containers/{containerId}/logs", CommandName: "container.logs.stream", Stream: true},
	{PathPattern: "/api/environments/{id}/ws/containers/{containerId}/stats", CommandName: "container.stats.stream", Stream: true},
	{PathPattern: "/api/environments/{id}/ws/containers/{containerId}/terminal", CommandName: "container.exec.stream", Stream: true},
	{PathPattern: "/api/environments/{id}/ws/system/stats", CommandName: "system.stats.stream", Stream: true},
})

func withVulnerabilityRoutes(routes []commandRoute) []commandRoute {
	for _, route := range vulnerability.Routes() {
		routes = append(routes, commandRoute{Method: route.Method, PathPattern: "/api" + route.Path, CommandName: route.CommandName})
	}
	return routes
}

var commandRoutesIndex = buildCommandRouteIndexInternal(commandRoutes)

func ResolveEdgeCommandName(method, requestPath string, stream bool) mo.Option[string] {
	method = strings.ToUpper(strings.TrimSpace(method))
	requestPath = normalizeCommandPathInternal(requestPath)

	route, ok := commandRoutesIndex.resolveInternal(method, requestPath, stream).Get()
	if !ok {
		return mo.None[string]()
	}

	if route.LocalOnly {
		return mo.None[string]()
	}

	return mo.Some(route.CommandName)
}

func ValidateEdgeCommand(commandName, method, requestPath string, stream bool) bool {
	resolved, ok := ResolveEdgeCommandName(method, requestPath, stream).Get()
	return ok && resolved == strings.TrimSpace(commandName)
}

func AdvertisedEdgeCommands() []string {
	seen := make(map[string]struct{}, len(commandRoutes))
	commands := make([]string, 0, len(commandRoutes))
	for _, route := range commandRoutes {
		if route.LocalOnly {
			continue
		}
		if _, ok := seen[route.CommandName]; ok {
			continue
		}
		seen[route.CommandName] = struct{}{}
		commands = append(commands, route.CommandName)
	}
	for _, d := range features.Modules() {
		commands = append(commands, d.Capability)
	}
	return commands
}

func normalizeCommandPathInternal(requestPath string) string {
	if idx := strings.IndexByte(requestPath, '?'); idx >= 0 {
		requestPath = requestPath[:idx]
	}
	// No trimming: the hub refuses whitespace in paths, and the command must
	// resolve the same segments the hub checked (#264).
	if requestPath == "" {
		return "/"
	}
	return kit.Ternary(requestPath[0] != '/', "/"+requestPath, requestPath)
}

func splitCommandPathInternal(p string) []string {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func isCommandParamInternal(segment string) bool {
	return strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}")
}

func buildCommandRouteIndexInternal(routes []commandRoute) commandRouteIndexInternal {
	index := commandRouteIndexInternal{roots: make(map[commandRouteKey]*commandRouteNode)}

	for i := range routes {
		route := &routes[i]
		key := commandRouteLookupKeyInternal(route.Method, route.Stream)
		root := index.roots[key]
		if root == nil {
			root = &commandRouteNode{}
			index.roots[key] = root
		}
		root.insertInternal(route)
	}

	return index
}

func commandRouteLookupKeyInternal(method string, stream bool) commandRouteKey {
	if stream {
		return commandRouteKey{Stream: true}
	}
	return commandRouteKey{Method: strings.ToUpper(strings.TrimSpace(method))}
}

func (n *commandRouteNode) insertInternal(route *commandRoute) {
	current := n
	for _, part := range splitCommandPathInternal(route.PathPattern) {
		if isCommandParamInternal(part) {
			if current.param == nil {
				current.param = &commandRouteNode{}
			}
			current = current.param
			continue
		}
		if current.static == nil {
			current.static = make(map[string]*commandRouteNode)
		}
		next := current.static[part]
		if next == nil {
			next = &commandRouteNode{}
			current.static[part] = next
		}
		current = next
	}
	if current.route != nil {
		panic("duplicate edge command route: " + route.PathPattern)
	}
	current.route = route
}

func (i commandRouteIndexInternal) resolveInternal(method, requestPath string, stream bool) mo.Option[*commandRoute] {
	root := i.roots[commandRouteLookupKeyInternal(method, stream)]
	if root == nil {
		return mo.None[*commandRoute]()
	}

	route := root.resolvePartsInternal(splitCommandPathInternal(requestPath))
	if route == nil {
		return mo.None[*commandRoute]()
	}
	return mo.Some(route)
}

// A literal branch wins only when the complete path matches. Runtime routes
// under literal environment 0 must not hide existing wildcard environment routes.
func (n *commandRouteNode) resolvePartsInternal(parts []string) *commandRoute {
	if len(parts) == 0 {
		return n.route
	}
	if next := n.static[parts[0]]; next != nil {
		if route := next.resolvePartsInternal(parts[1:]); route != nil {
			return route
		}
	}
	if parts[0] != "" && n.param != nil {
		return n.param.resolvePartsInternal(parts[1:])
	}
	return nil
}
