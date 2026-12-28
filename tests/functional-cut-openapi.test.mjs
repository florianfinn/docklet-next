import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";

const read = (name) => JSON.parse(readFileSync(new URL(`../api/${name}`, import.meta.url), "utf8"));
const methods = new Set(["get", "post", "put", "patch", "delete", "head", "options", "trace"]);
const laterOperations = new Map([
 ["POST /environments/0/runtime-runs/{runId}/skip-health-wait", "skip-runtime-health-wait"],
  // M38 contract foundation: proxy adoption (#592) and update eligibility (#594).
  ["POST /modules/proxy/instances/{instanceId}/adopt", "adopt-proxy-instance"],
  ["GET /environments/{id}/updater/projects/{projectId}/update-eligibility", "get-update-eligibility"],
  // M38: fresh manual check of one container (#595).
  ["POST /environments/{id}/updater/containers/{containerId}/check", "check-container-update"],
  ["POST /tailnet/test", "test-tailnet"],
  ["GET /environments/{id}/vulnerabilities/candidates/runs/{activityId}", "get-vulnerability-candidate-run"],
  // Hub-only release list refresh for the explicit update recheck.
  ["POST /system/releases/refresh", "refresh-releases"],
  // M46: hub-only combined update (#682).
  ["POST /system/upgrade/all", "start-update-all"],
  ["GET /system/upgrade/all", "get-update-all"],
  // Hub-only admission preview of the combined update (#797).
  ["GET /system/upgrade/all/preview", "preview-update-all"],
  // M63 preparation progress of a pending stack update: hub read and agent receiver read (#871).
  ["GET /environments/{id}/updater/projects/{projectId}/update-preparation/{key}", "get-update-preparation"],
  ["GET /environments/0/runtime-target/progress/{key}", "get-runtime-target-progress"],
  // M64 revision-checked env-write label edit on the host holding the project (#853).
  ["PUT /environments/{id}/projects/{projectId}/env-write", "set-project-env-write"],
  // M47: hub-only host container lanes (#693).
  ["GET /environments/{id}/history/containers", "get-host-container-history"],
  // M29 first-run claim and stored sign-in policy (#518).
  ["POST /setup/identity", "claim-setup-identity"],
  ["GET /auth/sign-in", "get-sign-in"],
  ["PUT /auth/sign-in", "update-sign-in"],
  // Hub-only tailnet route administration (#573).
  ["GET /tailnet/status", "get-tailnet-status"],
  ["POST /tailnet/reset", "reset-tailnet"],
  ["GET /settings/connections/tailnet", "get-tailnet-settings"],
  ["PUT /settings/connections/tailnet", "update-tailnet-settings"],
  // Removal of the saved tailnet credential (#886).
  ["DELETE /settings/connections/tailnet", "remove-tailnet-credential"],
  // M27 proxy contract foundation (#473/#474).
  ["POST /environments/{id}/modules/proxy/apply", "apply-proxy-operation"],
  ["GET /environments/{id}/modules/proxy/discover", "discover-proxy-containers"],
  ["POST /environments/{id}/modules/proxy/fence", "fence-proxy-operation"],
  ["POST /environments/{id}/modules/proxy/inventory", "get-proxy-inventory"],
  ["GET /environments/{id}/modules/proxy/operations/{operationId}", "get-host-proxy-operation"],
  ["POST /environments/{id}/modules/proxy/read", "read-proxy-configuration"],
  ["POST /environments/{id}/modules/proxy/release", "release-host-proxy-operation"],
  ["GET /modules/proxy/discover", "discover-proxy-instances"],
  ["GET /modules/proxy/instances", "list-proxy-instances"],
  ["POST /modules/proxy/instances", "create-proxy-instance"],
  ["DELETE /modules/proxy/instances/{instanceId}", "remove-proxy-instance"],
  ["GET /modules/proxy/instances/{instanceId}", "get-proxy-instance"],
  ["PUT /modules/proxy/instances/{instanceId}", "update-proxy-instance"],
  ["GET /modules/proxy/instances/{instanceId}/operations", "list-proxy-operations"],
  ["POST /modules/proxy/instances/{instanceId}/operations", "create-proxy-operation"],
  ["GET /modules/proxy/operations/{operationId}", "get-proxy-operation"],
  ["POST /modules/proxy/operations/{operationId}/release", "release-proxy-operation"],
  // M28 proxy contract foundation (#492/#493).
  ["POST /environments/{id}/modules/proxy/certificate-check", "check-host-proxy-certificate"],
  ["POST /environments/{id}/modules/proxy/resolvers", "create-host-proxy-resolver"],
  ["POST /modules/proxy/instances/{instanceId}/certificate-check", "check-proxy-certificate"],
  ["POST /modules/proxy/instances/{instanceId}/resolvers", "create-proxy-resolver"],
 ["GET /modules", "list-modules"],
 ["DELETE /modules/{id}/data", "delete-module-data"],
 ["DELETE /environments/{id}/modules/{module}/data", "delete-host-module-data"],
  ["POST /environments/{id}/images/vulnerabilities/active-summaries", "get-active-image-vulnerability-summaries"],
  ["GET /environments/{id}/vulnerabilities/candidates", "get-vulnerability-candidates"],
  ["POST /environments/{id}/vulnerabilities/candidates/scan", "scan-vulnerability-candidates"],
  ["GET /environments/{id}/vulnerabilities/advisories/{key}", "get-vulnerability-advisory"],
  ["POST /stack-import", "import-stack-source"],
  ["PUT /environments/{id}/notifications/settings/{targetId}", "update-notification-settings"],
  ["GET /environments/{id}/notifications/settings/{targetId}", "get-notification-settings"],
  ["DELETE /environments/{id}/notifications/settings/{targetId}", "delete-notification-settings"],
  ["POST /environments/{id}/notifications/test/{targetId}", "test-notification"],

  ["GET /auth/me/ui-preferences", "get-my-ui-preferences"],
  ["PUT /auth/me/ui-preferences/{section}", "put-my-ui-preferences"],
  ["GET /environments/{id}/history/sample", "get-history-sample"],
  ["GET /environments/{id}/containers/{containerId}/history", "get-container-history"],
  ["GET /environments/{id}/projects/{projectId}/history", "get-project-history"],
  ["GET /environments/{id}/history/host", "get-host-history"],
  ["GET /environments/{id}/runtime-conditions", "get-runtime-conditions"],
  ["GET /history/capacity", "get-history-capacity"],
  ["GET /service-widgets", "list-service-widgets"],
  ["GET /service-widgets/{kind}", "get-service-widget"],
  ["GET /service-widgets/{kind}/config", "get-service-widget-config"],
  ["PUT /service-widgets/{kind}/config", "put-service-widget-config"],
  ["POST /service-widgets/{kind}/test", "test-service-widget"],
  ["POST /service-widgets/overseerr/requests/{requestId}/approve", "approve-service-widget-request"],
  ["POST /service-widgets/overseerr/requests/{requestId}/decline", "decline-service-widget-request"],
  ["POST /backup-targets/test", "test-backup-target-draft"],
  ["GET /environments/{id}/volumes/_collection/binds", "list-volume-binds"],
  ["POST /environments/{id}/volumes/_collection/binds/size", "measure-volume-bind"],
  ["POST /users/{userId}/disable", "disable-user"],
  ["POST /users/{userId}/enable", "enable-user"],
  ["POST /users/{userId}/reset-password", "reset-user-password"],
  ["PUT /users/{userId}/administrator", "set-user-admin"],
  ["PUT /users/{userId}/app-assignments", "set-user-app-assignments"],
  ["POST /environments/{id}/agent/restart", "restartEnvironmentAgent"],
  ["GET /environments/{id}/agent/restarts/{runId}", "getEnvironmentAgentRestart"],
  ["GET /environments/{id}/agent/restarts/latest", "getEnvironmentLatestAgentRestart"],
  ["PUT /environments/{id}/containers/{containerId}/origin", "assign-container-origin"],
  ["DELETE /environments/{id}/containers/{containerId}/origin", "reset-container-origin"],
  ["POST /environments/{id}/containers/{containerId}/recreate", "recreate-container"],
  ["POST /environments/{id}/projects/{projectId}/stop", "stop-project"],
  ["GET /environments/{id}/auto-heal", "get-auto-heal-settings"],
  ["PUT /environments/{id}/auto-heal", "update-auto-heal-settings"],
  ["GET /backup-targets", "list-backup-targets"],
  ["POST /backup-targets", "create-backup-target"],
  ["DELETE /backup-targets/{id}", "retire-backup-target"],
  ["GET /backup-targets/{id}", "get-backup-target"],
  ["PUT /backup-targets/{id}", "update-backup-target"],
  ["GET /backup-targets/{id}/recovery-key", "get-backup-target-recovery-key"],
  ["POST /backup-targets/{id}/test", "test-backup-target"],
  ["GET /environments/{id}/volumes/backups/overview", "get-volume-backup-overview"],
  ["GET /environments/{id}/volumes/backups/repository", "get-volume-backup-repository"],
  ["POST /environments/{id}/volumes/backups/repository/check", "check-volume-backup-repository"],
  ["GET /environments/{id}/volumes/backups/targets/local/recovery-key", "get-local-backup-recovery-key"],
  ["PUT /environments/{id}/volumes/backups/targets/local/recovery-key", "attach-local-backup-recovery-key"],
  ["GET /environments/{id}/volumes/backups/targets/{targetId}/references", "get-volume-backup-target-references"],
  ["POST /environments/{id}/volumes/backups/targets/{targetId}/test", "test-host-backup-target"],

  ["POST /environments/{id}/vulnerabilities/scan", "scan-host-vulnerabilities"],
  ["GET /environments/{id}/vulnerabilities/runs/{activityId}", "get-vulnerability-scan-run"],
  ["GET /environments/{id}/vulnerabilities/runs", "list-vulnerability-scan-runs"],
  ["GET /environments/{id}/updater/policies/{kind}/{targetId}", "get-auto-update-policy"],
  ["PUT /environments/{id}/updater/policies/{kind}/{targetId}", "set-auto-update-policy"],
  ["GET /environments/{id}/updater/policies", "list-update-policies"],
  ["POST /updater/check-all", "check-all-updates"],
  ["POST /environments/{id}/containers/{containerId}/previous-image/restore", "restore-container-image"],
  ["GET /environments/{id}/updater/system-image-hints", "get-system-image-hints"],
  ["POST /environments/{id}/updater/projects/{projectId}/update", "update-project-images"],
  ["POST /environments/{id}/updater/{kind}/{targetId}/restore-points/{pointId}/restore", "restore-update"],
  ["GET /environments/{id}/updater/projects/{projectId}/baseline", "get-update-baseline"],
  ["GET /environments/{id}/updater/{kind}/{targetId}/restore-points", "list-restore-points"],
  ["DELETE /environments/{id}/updater/{kind}/{targetId}/restore-points/{pointId}", "delete-restore-point"],
  ["GET /environments/{id}/updater/restore-points", "list-host-restore-points"],
  ["DELETE /environments/{id}/updater/restore-points/{pointId}", "delete-host-restore-point"],
  ["GET /environments/{id}/volumes/_collection/prune", "plan-volume-prune"],
  ["GET /hub/discovery", "discoverHub"],
	["GET /auth/mode", "get-sign-in-mode"],
  ["GET /capabilities", "get-capabilities"],
  ["GET /backups/maintenance", "get-system-backup-maintenance"],
  ["GET /backups/storage", "get-system-backup-storage"],
  ["GET /backups/copy-key", "get-system-backup-copy-key"],
  ["DELETE /backups/plain-copies/{targetId}/{id}", "delete-plain-system-backup-copy"],
  ["POST /backups/upload", "import-system-backup-upload"],
  ["GET /backups/{id}/download", "download-system-backup"],
  ["GET /environments/0/runtime-runs/{runId}", "get-runtime-run-outcome"],
  ["GET /environments/{id}/runtime-runs/{runId}", "get-hub-runtime-run"],
  ["POST /environments/0/runtime-registration", "register-runtime-executor"],
  ["POST /environments/0/runtime-runs", "execute-runtime-run"],
  ["POST /environments/0/runtime-runs/{runId}/cancel", "cancel-runtime-run"],
  ["POST /environments/0/runtime-target", "resolve-runtime-target"],
  ["POST /environments/{id}/runtime-runs/{runId}/cancel", "cancel-hub-runtime-run"],
  ["POST /environments/{id}/runtime-runs/{runId}/skip-health-wait", "skip-hub-runtime-health-wait"],
  ["POST /environments/{id}/runtime-runs/{runId}/release", "release-runtime-run"],
  ["GET /environments/{id}/volumes/_collection/counts", "get-volume-usage-counts"],
  ["GET /environments/{id}/volumes/_collection/sizes", "get-volume-sizes"],
  ["POST /environments/{id}/volumes/_collection/prune", "prune-volumes"],
  // M52: local-only image observation for untracked Compose containers (#736, AUTO-17).
  ["GET /environments/{id}/image-updates/check-local", "check-local-image-update"],
]);
const replacedRoutes = new Map([
  ["GET /environments/{id}/notifications/settings/{provider}", "GET /environments/{id}/notifications/settings/{targetId}"],
  ["DELETE /environments/{id}/notifications/settings/{provider}", "DELETE /environments/{id}/notifications/settings/{targetId}"],
  ["POST /environments/{id}/notifications/test/{provider}", "POST /environments/{id}/notifications/test/{targetId}"],
  ["GET /environments/{id}/volumes/counts", "GET /environments/{id}/volumes/_collection/counts"],
  ["GET /environments/{id}/volumes/sizes", "GET /environments/{id}/volumes/_collection/sizes"],
  ["POST /environments/{id}/volumes/prune", "POST /environments/{id}/volumes/_collection/prune"],
]);
const retiredSystemRecovery = new Map([
  ["GET /backups/volumes/config", "get-system-volume-backup-config"],
  ["PUT /backups/volumes/config", "update-system-volume-backup-config"],
  ["GET /backups/volumes/options", "list-system-volume-backup-options"],
  ["POST /backups/volumes/run", "run-system-volume-backups"],

  ["PUT /backups/recovery-key", "set-system-backup-recovery-key"],
  ["POST /backups/recovery-key/generate", "generate-system-backup-recovery-key"],
  ["POST /backups/{id}/files/browse", "browse-system-backup-files"],
  ["POST /backups/{id}/restore-files", "restore-system-backup-files"],
]);
const retiredM20 = new Map([["GET /environments/{id}/webhooks", "list-webhooks"], ["POST /environments/{id}/webhooks", "create-webhook"], ["DELETE /environments/{id}/webhooks/{webhookId}", "delete-webhook"], ["PATCH /environments/{id}/webhooks/{webhookId}", "update-webhook"]]);
// M21 removed the retired deployment snippet route with its generator (#362).
const retiredM21 = new Map([
  ["GET /environments/{id}/deployment", "getDeploymentSnippets"],
  ["POST /environments/{id}/system/upgrade/all", "trigger-update-all"],
  ["GET /environments/{id}/system/upgrade/all/status", "update-all-status"],
]);
const operations = (document) => new Map(
  Object.entries(document.paths).flatMap(([path, entries]) =>
    Object.entries(entries)
      .filter(([method]) => methods.has(method))
      .map(([method, operation]) => [`${method.toUpperCase()} ${path}`, operation.operationId]),
  ),
);

test("the functional cut removes only the reviewed OpenAPI operations", () => {
  const baseline = operations(read("openapi.before-cut.json"));
  const current = operations(read("openapi.json"));
  const manifest = read("removed-operations.json");
  const removed = new Map(manifest.removedOperations.map(({ method, path, operationId }) =>
    [`${method} ${path}`, operationId],
  ));

  assert.equal(baseline.size, manifest.baselineOperations);
  assert.equal(current.size, manifest.remainingOperations + laterOperations.size - retiredSystemRecovery.size - replacedRoutes.size - retiredM20.size - retiredM21.size);
  assert.equal(removed.size, manifest.removedOperations.length);
  assert.equal(removed.size, 163);
  for (const [key, id] of removed) {
    assert.equal(baseline.get(key), id, `removed operation must exist in the baseline: ${key}`);
    assert.equal(current.has(key), false, `removed route reappeared: ${key}`);
    assert.equal([...current.values()].includes(id), false, `removed operation ID reappeared: ${id}`);
  }
  for (const [key, id] of baseline) {
    if (removed.has(key)) continue;
    if (retiredSystemRecovery.has(key) || retiredM20.has(key) || retiredM21.has(key)) {
      assert.equal(id, retiredSystemRecovery.get(key) ?? retiredM20.get(key) ?? retiredM21.get(key));
      assert.equal(current.has(key), false, `obsolete system recovery route remains: ${key}`);
      assert.equal([...current.values()].includes(id), false, `obsolete system recovery ID remains: ${id}`);
      continue;
    }
    assert.equal(current.get(replacedRoutes.get(key) ?? key), id, `retained operation changed: ${key}`);
    if (replacedRoutes.has(key)) assert.equal(current.has(key), false, `provider route remains: ${key}`);
  }
  for (const [key, id] of current) {
    if (laterOperations.has(key)) {
      assert.equal(id, laterOperations.get(key));
      continue;
    }
    assert.ok(baseline.has(key), `unexpected operation added during the cut: ${key}`);
  }
});

test("health-wait skip has typed hub and receiver controls with cancel access", () => {
  const spec = read("openapi.json");
  const path = "/environments/{id}/runtime-runs/{runId}/skip-health-wait";
  const operation = spec.paths[path].post;
  assert.equal(operation.operationId, "skip-hub-runtime-health-wait");
  assert.deepEqual(operation.responses["409"].content["application/json"].schema,
    operation.responses["200"].content["application/json"].schema);
  assert.equal(spec.paths["/environments/0/runtime-runs/{runId}/skip-health-wait"].post.operationId, "skip-runtime-health-wait");
  const receiver = spec.paths["/environments/0/runtime-runs/{runId}/skip-health-wait"].post;
  assert.ok(Array.isArray(receiver.responses["409"].content["application/json"].schema.oneOf), "control refusal and receipt identity error are both declared");
  assert.deepEqual(receiver.responses["409"].content["application/json"].schema.oneOf[0], receiver.responses["200"].content["application/json"].schema);
  assert.ok(receiver.responses["409"].content["application/json"].schema.oneOf[1], "receipt identity errors remain documented");
  const rules = readFileSync(new URL("../backend/internal/access/rules.go", import.meta.url), "utf8");
  assert.match(rules, /"skip-hub-runtime-health-wait":\s+Rule\{Kind: OwnRun\}/);
});

test("health-wait handle registration stays confined to plain deploy workers", () => {
  const source = (path) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8");
  const worker = source("backend/internal/activity/runtime_worker.go");
  assert.match(worker, /case RuntimeDeployProject, RuntimeRedeployProject:[\s\S]*?projects.NewHealthWaitSkip[\s\S]*?case RuntimeUpdateProject:/);
  for (const [entry, path] of [
    ["update and restore", "backend/internal/project/lifecycle_workflow.go"],
    ["recovery", "backend/internal/project/lifecycle_recovery.go"],
    ["observed update", "backend/internal/project/lifecycle_observed.go"],
    ["UpdateServices", "backend/pkg/projects/coordinator.go"],
    ["proxy", "backend/internal/proxy/resolver/runtime.go"],
    ["self-update", "backend/internal/selfupdate/runtime.go"],
  ]) {
    assert.doesNotMatch(source(path), /(?:New|With)HealthWaitSkip\(/, entry);
  }
  assert.match(source("backend/pkg/projects/cmds.go"), /Wait:\s+true/);
  // The key is private to projects; these are all production constructor/attachment sites.
  const registrations = readdirSync(new URL("../backend/", import.meta.url), {recursive: true})
    .filter(path => path.endsWith(".go") && !path.endsWith("_test.go"))
    .flatMap(path => [...source(`backend/${path}`).matchAll(/(?:New|With)HealthWaitSkip\(/g)].map(match => `${path}:${match[0]}`)).sort();
  assert.deepEqual(registrations, [
    "internal/activity/runtime_worker.go:NewHealthWaitSkip(",
    "internal/activity/runtime_worker.go:WithHealthWaitSkip(",
    "pkg/projects/health_wait_skip.go:NewHealthWaitSkip(",
    "pkg/projects/health_wait_skip.go:WithHealthWaitSkip(",
    "pkg/projects/health_wait_skip.go:WithHealthWaitSkip(",
  ]);
  assert.doesNotMatch(source("backend/internal/selfupdate/runtime.go"), /projects\.ComposeUp\(/);

});

test("health-wait producer message codes belong to the published activity vocabulary", () => {
  const spec = read("openapi.json");
  const published = spec.components.schemas.ActivityMessage.properties.code.enum;
  for (const code of ["deploy.health-wait-skipped", "runtime.health-wait-skip-accepted"]) {
    assert.ok(published.includes(code), `${code} must be declared before its producer emits it`);
  }
});
