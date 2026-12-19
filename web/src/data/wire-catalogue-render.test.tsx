// Source: docklet-next/issues/357
// Revision: b5068aff3da7eac11f208d1f4d8c9068d4a8c073
// Retrieved: 2026-11-06
// License: Apache-2.0
// Deviations: Original total catalogue maps for rendered contract enums; M21 #438 candidate and manifest-refusal render proofs. M21 #438: candidate checks and verified updates. M24 S6: observed recovery and update UI follow-ups; optional-module foundation (#472). M27 proxy outcome render proofs (#473/#474). M63 #871 preparation state render proof. M64 host removal refusal render proofs. M64 #533 drift-unavailable reason render proof.

import { FleetProgressCard } from "@/shared/components/updates/fleet-progress";
import { BindingRefusal } from "@/shared/components/updates/binding-refusal";
import {AdoptionStatus} from "@/features/proxy/AdoptionStatus";
import {instance as proxyInstance, Providers as ProxyProviders} from "@/features/proxy/proxy.test-support";
import {render} from "@testing-library/react";
import { tailnetError, tailnetState, tailnetTest } from "@/features/connections/tailnet-render.test-support";
import { decodeProxyOperation, proxyOutcome } from "./http/proxy-decoder";
import { renderHook } from "@testing-library/react";
import { runtimeResponseError } from "./http/runtime-mapping";
import { IntlProvider } from "use-intl";
import { catalogs } from "@/app/i18n/catalog";
import { useCommandError } from "./use-command-error";
import recoveryFixture from "./http/testdata/update-recovery.json";
import { UpdateRecovery } from "@/shared/components/updates/update-recovery";
import { PreparationRows } from "@/shared/components/updates/preparation-rows";
import { DriftUnavailableText } from "@/shared/components/updates/image-drift";
import { renderWithApp } from "@/test/render";
import { CandidateState, CandidateRunStatus } from "@/features/security/CandidateChecks";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { BACKUP_KIND_KEY_PREFIX } from "./wire-catalogue-states";
import { setAppLocale } from "@/app/i18n/locale-store";
import { widgetErrorKey } from "@/features/dashboard/services/widget-meta";
import { BackupError, backupErrorMessage } from "./backup-error";
import { AdapterOutcomeError } from "./capability";
import { SettingsProblemError, settingsErrorMessage } from "./settings-error";
import { importProblemMessage } from "./wire-catalogue-import";
import { mapActivityDetail } from "./http/map-dto";
import { renderMessage, renderRun } from "./message-code";
import { simulationStore } from "./demo/simulation";
import { GUARDED_WIRE_ENUMS } from "./wire-catalogue.test-support";
import { HostRemovalBlockedError } from "./http/host-commands";
import { useHostError } from "@/features/hosts/use-host-error";
import { HostRemovalRuns } from "@/features/hosts/HostCard";
import { de, en, at, moduleError, advisoryUsage, imageError, commandError, volumeOrNetworkError, backupStatus, backupTargets, hubBackup, restartPhase, restartFailure, historyState, prune, scanStatus, systemHint, notificationResult } from "./wire-catalogue-render.test-support";

beforeEach(() => { setAppLocale("de"); simulationStore.set((state) => ({ ...state, latency: "instant", live: false })); });
afterEach(() => { vi.restoreAllMocks(); simulationStore.reset(); });

function activityMessage(code: "runtime.wait-timeout" | "runtime.waiter-disconnected" | "runtime.target-removed" | "run.fresh") {
  const run = mapActivityDetail({ activity: { id: "example", type: "health", environmentId: "example", status: "running", startedAt: at, createdAt: at }, messages: [{ id: "example-message", activityId: "example", code, message: "English producer fallback", level: "info", createdAt: at }], output: [], stepTrace: [], outputTruncated: false });
  return renderMessage(run.log[0]!, "de");
}

// Read at runtime: the web image build type-checks web/ without the repository's types/ tree.
type ProxyFixture = { state: string; reason?: string; body: unknown };
const proxyFixtures = JSON.parse(readFileSync(resolve(process.cwd(), "../types/proxy/testdata/outcomes.json"), "utf8")) as ProxyFixture[];

// Each row names a representative property of one distinct guarded union and its real consumer.
function proxyMessage(reason: boolean) {
  const fixture = proxyFixtures.find((row) => row.state === "applied-unverified" && row.reason === "logs-unavailable")!;
  const view = proxyOutcome(decodeProxyOperation(fixture.body));
  return renderMessage({ code: reason ? view.reasonKey! : view.labelKey, params: {} }, "de");
}
const fleetRender = () => render(<IntlProvider locale="de" messages={catalogs.de}><FleetProgressCard status={{ active: false, phase: "settled", outcome: "partial", targetVersion: "1.0.1", agents: [{ environmentId: "example", opId: "operation", state: "skipped", outcome: "unknown", code: "update.hub-failed" }] }} /></IntlProvider>).container.textContent ?? "";
const proofs = [
  { property: "ActivityRuntimeHTTPError.code", member: "compose.env-attribution-unavailable", key: "runMessages.envAttributionUnavailable", render: () => renderHook(() => useCommandError(), { wrapper: ({ children }) => <IntlProvider locale="de" messages={catalogs.de}>{children}</IntlProvider> }).result.current(runtimeResponseError({ error: { code: "compose.env-attribution-unavailable" } }, 503)) },
  { property: "SystemFleetUpdateStatus.phase", member: "settled", key: "runMessages.fleet.settled", render: fleetRender },
  { property: "SystemFleetUpdateStatus.outcome", member: "partial", key: "runMessages.fleet.partial", render: fleetRender },
  { property: "SystemFleetUpdateTarget.state", member: "skipped", key: "runMessages.fleet.skipped", render: fleetRender },
  { property: "SystemFleetUpdateTarget.outcome", member: "unknown", key: "runMessages.selfUpdate.unknown", render: fleetRender },
  { property: "SystemFleetUpdateTarget.code", member: "update.hub-failed", key: "images.errors.update_hub-failed", render: fleetRender },
 {property:"ImageBinding.reason",member:"include-extends",key:"images.errors.binding_include-extends",render:()=>render(<IntlProvider locale="de" messages={catalogs.de}><BindingRefusal binding={{scope:"project",reason:"include-extends"}} /></IntlProvider>).container.textContent ?? ""},
 {property:"ProxyAdoption.reason",member:"source-changed",key:"proxyContract.adoption.reasons.source-changed",render:()=>render(<ProxyProviders locale="de"><AdoptionStatus value={{outcome:"refused",reason:"source-changed",instance:proxyInstance}} /></ProxyProviders>).container.textContent ?? ""},
 {property:"ProxyAdoption.outcome",member:"adopted",key:"proxyContract.adoption.adopted",render:()=>render(<ProxyProviders locale="de"><AdoptionStatus value={{outcome:"adopted",instance:proxyInstance,operationId:"example"}} /></ProxyProviders>).container.textContent ?? ""},
  { property: "TailnetProblem.code", member: "tailnet.key-mint-failed", key: "tailnetContract.codes.key-mint-failed", render: () => tailnetError("tailnet.key-mint-failed") },
  { property: "TailnetConnection.code", member: "tailnet.not-connected", key: "tailnetContract.codes.not-connected", render: () => tailnetError("tailnet.not-connected") },
  { property: "TailnetProvisioning.code", member: "tailnet.credential-rejected", key: "tailnetContract.codes.credential-rejected", render: () => tailnetError("tailnet.credential-rejected") },
  { property: "TailnetConnection.state", member: "control-unreachable", key: "tailnetContract.connection.control-unreachable", render: () => tailnetState("connection") },
  { property: "TailnetProvisioning.state", member: "rejected", key: "tailnetContract.provisioning.rejected", render: () => tailnetState("provisioning") },
  { property: "TailnetHostPeer.state", member: "unknown", key: "tailnetContract.peer.unknown", render: () => tailnetState("peer") },
  { property: "TailnetTestCheck.code", member: "tailnet.mint-refused", key: "connections.mint-refused", render: () => tailnetTest() },
  { property: "TailnetTestCheck.state", member: "fail", key: "connections.steps.testStates.fail", render: () => tailnetTest() },
 {property:"ProxyOperation.state",member:"applied-unverified",key:"proxyContract.states.applied-unverified",render:()=>proxyMessage(false)},
 {property:"ProxyProblem.code",member:"logs-unavailable",key:"proxyContract.reasons.logs-unavailable",render:()=>proxyMessage(true)},
 {property:"ModulesModuleProblem.code",member:"module-on",key:"settings.modules.codes.module-on",render:()=>moduleError()},
  { property: "UpdaterRecoveryResult.outcome", member: "restored", key: "images.errors.recovery_restored", render: () => renderWithApp(<UpdateRecovery run={renderRun(mapActivityDetail({ activity: { id: "example", type: "project_update", environmentId: "example", status: "failed", startedAt: at, createdAt: at, imageLifecycle: recoveryFixture[0] as never }, messages: [], output: [], stepTrace: [], outputTruncated: false }), "de")} />).container.textContent ?? "" },
  { property: "VulnerabilityCandidateResult.state", member: "queued", key: "security.candidates.states.queued", render: () => renderWithApp(<CandidateState state="queued" />).container.textContent ?? "" },
  { property: "VulnerabilityCandidateRun.status", member: "running", key: "security.historyStatus.running", render: () => renderWithApp(<CandidateRunStatus status="running" />).container.textContent ?? "" },
  { property: "VulnerabilityScanResult.errorCode", member: "candidate.unavailable", key: "images.errors.candidate_unavailable", render: () => imageError("candidate.unavailable") },
  { property: "VulnerabilityScanResult.errorCode", member: "candidate.deferred", key: "images.errors.candidate_deferred", render: () => imageError("candidate.deferred") },
  { property: "UpdaterLifecycleResult.code", member: "update.candidate-changed", key: "images.errors.update_candidate-changed", render: () => imageError("update.candidate-changed") },
  { property: "VulnerabilityAdvisoryUsage.code", member: "image.usage-unavailable", key: "security.detail.usageUnavailable", render: () => advisoryUsage() },
  { property: "ActivityMessage.code", member: "runtime.wait-timeout", key: "runMessages.codes.runtime.wait-timeout", render: () => activityMessage("runtime.wait-timeout") },
  { property: "ActivityRuntimeAdmission.code", member: "runtime.wait-timeout", key: "runMessages.codes.runtime.wait-timeout", render: () => activityMessage("runtime.wait-timeout") },
  { property: "UpdaterAutoUpdatePolicy.code", member: "registry.unavailable", key: "images.errors.registry_unavailable", render: () => imageError("registry.unavailable") },
  { property: "ImageProblem.code", member: "image.pull-failed", key: "images.errors.image_pull-failed", render: () => imageError("image.pull-failed") },
  { property: "ImagePruneItem.code", member: "image.busy", key: "images.errors.image_busy", render: () => imageError("image.busy") },
  { property: "VulnerabilityProblem.code", member: "vulnerability.scan-timeout", key: "images.errors.vulnerability_scan-timeout", render: () => imageError("vulnerability.scan-timeout") },
  { property: "VulnerabilityScanResult.errorCode", member: "vulnerability.scan-timeout", key: "images.errors.vulnerability_scan-timeout", render: () => imageError("vulnerability.scan-timeout") },
  { property: "HistoryProblem.code", member: "history.unavailable", key: "images.errors.history_unavailable", render: () => imageError("history.unavailable") },
  { property: "PreferencesProblem.code", member: "preferences.invalid", key: "images.errors.preferences_invalid", render: () => imageError("preferences.invalid") },
  { property: "BackupProblem.code", member: "volume.backup.interrupted", key: "volumes.backupCodes.volume_backup_interrupted", render: () => backupErrorMessage(new AdapterOutcomeError({ kind: "error", code: "volume.backup.interrupted" }), de) },
  { property: "VolumeExistsError.code", member: "volume.exists", key: "volumes.errors.exists", render: () => volumeOrNetworkError("volume", "volume.exists") },
  { property: "BackupProblem.reason", member: "link", key: "volumes.uploadReasons.link", render: () => backupErrorMessage(new BackupError({ code: "volume.backup.upload-invalid", reason: "link" }), de) },
  { property: "VolumeRestoreRun.reason", member: "link", key: "volumes.uploadReasons.link", render: () => backupErrorMessage(new BackupError({ code: "volume.backup.upload-invalid", reason: "link" }), de) },
  { property: "VolumeHelperIncompatibleError.code", member: "volume.helper-incompatible", key: "volumes.errors.helper-incompatible", render: () => volumeOrNetworkError("volume", "volume.helper-incompatible") },
  { property: "VolumeHelperUnavailableError.code", member: "volume.helper-unavailable", key: "volumes.errors.helper-unavailable", render: () => volumeOrNetworkError("volume", "volume.helper-unavailable") },
  { property: "ContainerLogsDownloadProblem.code", member: "container.logs-too-large", key: "runMessages.codes.container.logs-too-large", render: () => commandError("container.logs-too-large") },
  { property: "ContainerProblem.code", member: "container.shell-invalid", key: "runMessages.codes.container.shell-invalid", render: () => commandError("container.shell-invalid") },
  { property: "EnvironmentHostProblem.code", member: "host.name-invalid", key: "runMessages.codes.host.name-invalid", render: () => commandError("host.name-invalid") },
  { property: "UserAccessProblem.code", member: "access.admin-required", key: "containers.operationReasons.accessAdminRequired", render: () => commandError("access.admin-required") },
  { property: "NetworkError.code", member: "network.overlap", key: "networks.errors.overlap", render: () => volumeOrNetworkError("network", "overlap") },
  { property: "WidgetProblem.code", member: "widget.disabled", key: "dashboard.services.errors.disabled", render: () => de(`dashboard.services.${widgetErrorKey({ code: "widget.disabled" })}`) },
  { property: "NotificationProblem.code", member: "notification.config-invalid", key: "settings.codes.notification.config-invalid", render: () => settingsErrorMessage(new SettingsProblemError("notification.config-invalid", 422), de) },
  { property: "SettingsProblem.code", member: "settings.activity-limit-invalid", key: "settings.codes.settings.activity-limit-invalid", render: () => settingsErrorMessage(new SettingsProblemError("settings.activity-limit-invalid", 422), de) },
  { property: "StackimportProblem.code", member: "import.registry-not-configured", key: "stacks.import.errors.registry-not-configured", render: () => importProblemMessage("import.registry-not-configured", de) },
  { property: "AutohealProblem.code", member: "autoheal.settings-invalid", key: "settings.codes.autoheal.settings-invalid", render: () => settingsErrorMessage(new SettingsProblemError("autoheal.settings-invalid", 422), de) },
  { property: "NotificationTestResponse.code", member: "notification.test-failed", key: "settings.codes.notification.test-failed", render: () => notificationResult() },
  { property: "NotificationTestResponse.reason", member: "delivery-auth", key: "settings.codes.delivery-auth", render: () => notificationResult() },
  { property: "VolumeBackupEntry.status", member: "partial", key: "volumes.backups.status.partial", render: () => backupStatus("partial") },
  { property: "VolumeRestoreRun.status", member: "partial", key: "volumes.backups.status.partial", render: () => backupStatus("partial") },
  { property: "BackupTarget.kind", member: "local", key: `${BACKUP_KIND_KEY_PREFIX}.local`, render: () => backupTargets() },
  { property: "BackupSystemBackupMaintenance.phase", member: "draining", key: "hubBackups.maintenancePhase.draining", render: () => hubBackup(true) },
  { property: "BackupSystemBackupRun.status", member: "succeeded", key: "hubBackups.statusValues.succeeded", render: () => hubBackup(false) },
  { property: "BackupTargetHostDelivery.state", member: "conflict", key: "settings.backups.deliveryConflict", render: () => backupTargets() },
  { property: "EnvironmentAgentRestartRun.state", member: "reserved", key: "hosts.restart.phases.reserved", render: () => restartPhase() },
  { property: "EnvironmentAgentRestartRun.code", member: "host.busy", key: "runMessages.restartRefused", render: () => restartFailure("host.busy") },
  { property: "EnvironmentEnvironmentRemovalBlocked.code", member: "run.busy", key: "hosts.card.removeRunsBusy", render: () => hostRemovalError("run.busy") },
  { property: "EnvironmentEnvironmentRemovalRun.state", member: "dispatching", key: "hosts.card.removeRunState.dispatching", render: () => render(<IntlProvider locale="de" messages={catalogs.de}><HostRemovalRuns runs={[{ runId: "example-run", type: "project_deploy", target: "Example stack", state: "dispatching", releasable: false }]} /></IntlProvider>).container.textContent ?? "" },
  { property: "RequestProblem.code", member: "request.path-encoded", key: "runMessages.pathEncoded", render: () => commandError("request.path-encoded") },
  { property: "HistoryBucket.state", member: "unhealthy", key: "history.states.unhealthy", render: () => historyState() },
  { property: "VolumePruneFailed.code", member: "volume.remove-failed", key: "volumes.prune.failedReasons.remove-failed", render: () => prune(true) },
  { property: "VolumePrunePlanCandidate.reason", member: "unused-anonymous", key: "volumes.prune.candidateReasons.unused-anonymous", render: () => prune(false) },
  { property: "VolumePruneSkipped.reason", member: "changed", key: "volumes.prune.skipReasons.changed", render: () => prune(true) },
  { property: "VulnerabilityScanRun.status", member: "interrupted", key: "security.historyStatus.interrupted", render: () => scanStatus() },
  { property: "UpdaterSystemImageHint.state", member: "available", key: "common.stackUpdates.hint.available", render: () => systemHint() },
  { property: "UpdaterSystemImageHint.kind", member: "tools", key: "hosts.components.tools", render: () => systemHint() },
  { property: "ProjectDriftUnavailable.reason", member: "containers", key: "common.stackUpdates.driftUnavailable.containers", render: () => render(<IntlProvider locale="de" messages={catalogs.de}><DriftUnavailableText value={{ reason: "containers", digest: "3f".repeat(32) }} /></IntlProvider>).container.textContent ?? "" },
  { property: "UpdaterPreparationService.state", member: "failed", key: "common.stackUpdates.preparationFailed", render: () => render(<IntlProvider locale="de" messages={catalogs.de}><PreparationRows rows={[{ name: "app", state: "failed" }]} /></IntlProvider>).container.textContent ?? "" },
 ] as const;

function hostRemovalError(code: "environment.runs-unsettled" | "run.busy") {
  const { result } = renderHook(() => useHostError(), { wrapper: ({ children }) => <IntlProvider locale="de" messages={catalogs.de}>{children}</IntlProvider> });
  return result.current(new HostRemovalBlockedError(code, []));
}

it.each(proofs)("renders $property / $member through its real consumer in German", async (proof) => {
  const text = await proof.render();
  expect(text).toContain(de(proof.key));
  expect(text).not.toContain(en(proof.key));
  expect(text).not.toContain(proof.member);
  expect(text).not.toContain("English producer fallback");
});

it("has a real render proof for every distinct guarded contract union", () => {
  const schemas = JSON.parse(readFileSync(resolve(process.cwd(), "../api/openapi.json"), "utf8")).components.schemas;
  const members = (property: string): string[] => { const [schema, field] = property.split("."); return schemas[schema!].properties[field!].enum; };
  const signature = (property: string) => JSON.stringify(members(property).toSorted());
  const guarded = new Set(GUARDED_WIRE_ENUMS.flatMap((family) => family.properties.map(signature)));
  expect(new Set(proofs.map((proof) => signature(proof.property)))).toEqual(guarded);
  for (const proof of proofs) expect(members(proof.property)).toContain(proof.member);
});

it.each(["runtime.wait-timeout", "runtime.waiter-disconnected", "runtime.target-removed", "run.fresh"] as const)("never falls back to producer text for the catalogued message %s", (code) => {
  expect(activityMessage(code)).toBe(de(`runMessages.codes.${code}`));
});

it("renders a declared update reason through the actual lifecycle DTO consumer", () => {
  const run = mapActivityDetail({ activity: { id: "example", type: "project_update", environmentId: "example", status: "failed", startedAt: at, createdAt: at, error: "English producer fallback", imageLifecycle: { runId: "example", verified: false, volumeDataIncluded: false, code: "registry.unavailable" } }, messages: [], output: [], stepTrace: [], outputTruncated: false });
  expect(renderRun(run, "de").error).toBe(de("images.errors.registry_unavailable"));
});


it.each(["en-US", "de"] as const)("renders the Edge log download refusal in %s", (locale) => {
  const { result } = renderHook(() => useCommandError(), {
    wrapper: ({ children }) => <IntlProvider locale={locale} messages={catalogs[locale]}>{children}</IntlProvider>,
  });
  const expected = catalogs[locale].runMessages.codes.container["logs-too-large"];
  expect(result.current(new AdapterOutcomeError({ kind: "error", code: "container.logs-too-large", status: 413 }))).toBe(expected);
});
