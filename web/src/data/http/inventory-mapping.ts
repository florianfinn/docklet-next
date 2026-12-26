// Source: docklet-next/issues/82
// Revision: 579ca3a12d93da7c7a6e68686d20425a642423fc
// Retrieved: 2026-10-17
// License: Apache-2.0
// Deviations: Original inventory DTO projections. M34 #547: definition variable and Compose name peers. M26 #462: raw bind sources independent of mount display syntax. Hub treated as a system workload like the agent. M64 #533: drift-unavailable detail and full-set drift digests.

import { safeRuntimeFile } from "../runtime-blocker";
import type { InventoryContainer } from "../nav-inventory";
import { sameImageReference, imageReferenceValue } from "@/domain/docker-reference";
import { serviceUpdateFor } from "./container-service-update";
import { checkResult } from "./update-decoders";
import type { components } from "@/api/generated/schema";
import type { ContainerInfo, ContainerState, DriftUnavailable, Health, ImageVersion, InventoryObservation, Service, Stack, UpdateInfo } from "@/domain/model";
import { SYSTEM_LABEL, systemRole } from "@/domain/system";
import { mapUpdateInfo } from "./update-mapping";
import { composeProjectOwner } from "./project-ownership";
import { representableId } from "./row-isolation";

export type ProjectRow = components["schemas"]["ProjectDetails"];
export type ContainerRow = components["schemas"]["ContainerSummary"];

const composeProjectName = /^[a-z0-9][a-z0-9_-]{0,127}$/;

export function projectHintFields(row: ProjectRow) {
  const hint = row.composeProjectHint;
  return typeof hint?.observed === "string" && composeProjectName.test(hint.observed)
    && typeof hint.stored === "string" && composeProjectName.test(hint.stored) && hint.observed !== hint.stored
    ? { composeProjectHint: hint }
    : {};
}

export function inventoryId(hostId: string, id: string): string {
  if (!hostId || !id || hostId.includes("~") || id.includes("~")) throw new Error("inventory.invalid-id");
  return `${hostId}~${id}`;
}

export function splitInventoryId(id: string): [string, string] {
  const parts = id.split("~");
  if (parts.length !== 2 || parts.some((part) => !part)) throw new Error("inventory.invalid-id");
  return parts as [string, string];
}

function imageVersion(ref: string): ImageVersion {
  if (!ref) throw new Error("inventory.invalid-image");
  const name = ref.split("@")[0] ?? "";
  const colon = name.lastIndexOf(":");
  if (colon > name.lastIndexOf("/")) return { repository: name.slice(0, colon), tag: name.slice(colon + 1) };
  // Docker reads a reference without tag and digest as latest; a digest alone names no tag.
  return { repository: name, tag: ref.includes("@") ? "" : "latest" };
}

function state(value: string): ContainerState {
  if (value === "running" || value === "restarting") return value;
  if (["exited", "dead", "created", "stopped", "not-created"].includes(value)) return "stopped";
  return "unknown";
}
function health(value: string): Health {
  if (value.includes("(unhealthy)")) return "unhealthy";
  if (value.includes("(healthy)")) return "healthy";
  if (value.includes("(starting)")) return "starting";
  return "none";
}

/** Short mount syntax with the daemon-reported volume name or bind source; other mounts show their target. */
function mountSpec(mount: NonNullable<ContainerRow["mounts"]>[number]): string {
  const source = mount.type === "volume" ? mount.name : mount.type === "bind" ? mount.source : undefined;
  return source ? `${source}:${mount.destination}${mount.rw === false ? ":ro" : ""}` : mount.destination;
}
export function mapContainer(row: ContainerRow, hostId: string, projects: ProjectRow[], inventory: InventoryObservation): InventoryContainer {
  if (!row || !representableId(row.id) || !Array.isArray(row.names) || typeof row.names[0] !== "string" || !row.names[0] || typeof row.state !== "string" || typeof row.status !== "string") throw new Error("inventory.invalid-container");
  const labels = row.labels ?? {};
  const project = labels["com.docker.compose.project"];
  const service = labels["com.docker.compose.service"];
  // Older responses without origin stay unknown; labels never grant editing authority.
  const origin = row.origin ?? "unknown";
  const originSource = row.originSource ?? "detected";
  const owner = composeProjectOwner(projects, project, row.id);
  const image = { ...imageVersion(row.image), ...(row.created > 0 ? { deployed: new Date(row.created * 1000).toISOString() } : {}) };
  return {
    redeployDisabled: row.redeployDisabled === true,
    imageId: row.imageId ? inventoryId(hostId, row.imageId) : undefined,
    imagePlatform: row.imagePlatform || "unknown",
    id: inventoryId(hostId, row.id), name: row.names[0].replace(/^\//, ""), hostId,
    ...(owner && origin === "compose" ? { stackId: inventoryId(hostId, owner.id), stackName: owner.name } : {}),
    ...(service ? { serviceName: service } : {}), origin, originSource, image,
    state: state(row.state), health: health(row.status),
    ports: (row.ports ?? []).filter((port, index, ports) => ports.findIndex((other) => other.publicPort === port.publicPort && other.privatePort === port.privatePort && other.type === port.type) === index).map((port) => ({ container: String(port.privatePort), ...(port.publicPort ? { host: String(port.publicPort) } : {}), ...(port.type === "tcp" || port.type === "udp" ? { protocol: port.type } : {}) })),
    networks: Object.keys(row.networkSettings?.networks ?? {}), mounts: (row.mounts ?? []).map(mountSpec), mountPoints: (row.mounts ?? []).map((m) => ({ spec: mountSpec(m), target: m.destination })),
    bindSources: (row.mounts ?? []).flatMap((m) => m.type === "bind" && m.source ? [m.source] : []),
    env: {}, restartPolicy: row.hostConfig?.restartPolicy ?? "", memLimitMb: (row.hostConfig?.memory ?? 0) / 1024 / 1024,
    update: mapUpdateInfo(row.updateInfo, image, row.image, inventory.stale), dockerLabels: labels, inventory,
    ...withServiceUpdate(serviceUpdateFor(row, projects, image, inventory.stale)),
  };
}

const withServiceUpdate = (serviceUpdate: UpdateInfo | undefined) => (serviceUpdate ? { serviceUpdate } : {});

/** First http(s) address from the Compose `x-arcane: urls` list; other schemes and malformed entries are skipped. */
export function stackAddress(urls: readonly string[] | null | undefined): string | undefined {
  for (const value of urls ?? []) {
    if (typeof value !== "string") continue;
    try {
      const url = new URL(value.trim());
      if ((url.protocol === "http:" || url.protocol === "https:") && url.hostname) return url.href;
    } catch { /* not a URL */ }
  }
  return undefined;
}

/** Checked references carry one of these states; failed, unknown and absent results are gaps. */
const CHECKED = new Set(["current", "version", "rebuild", "local"]);

/**
 * Reads the stack's check gaps per image reference. `missing` counts references without a result that no service
 * without a check time already stands for; failed checks and absent images count there only when no service shows them.
 * `hidden` says that such an unshown gap exists, so the shown services do not describe the whole stack.
 */
function updateGaps(info: NonNullable<ProjectRow["updateInfo"]>, services: Service[], images: string[]) {
  const notPulled = info.imagesNotPulled;
  const counted = Math.max(0, info.imageCount - info.checkedImageCount) + info.errorCount;
  // Without the reference list the counts cannot be attributed to services.
  if (!info.imageRefs) return { gaps: { missing: counted, notPulled }, hidden: counted > 0 || notPulled > 0 };
  let missing = 0;
  let hidden = false;
  for (const ref of info.imageRefs) {
    const result = imageReferenceValue(info.updateInfoByRef, ref);
    if (result && CHECKED.has(result.state)) continue;
    // A drifted service runs another image than its definition names; it stands for both.
    const shown = services.filter((service, i) => [images[i]!, info.serviceUpdates?.[service.name]?.imageRef].some((image) => !!image && sameImageReference(image, ref)) && !CHECKED.has(service.update.state));
    if (!shown.length) hidden = true;
    if (info.notPulledImageRefs?.some((absent) => sameImageReference(absent, ref))) continue;
    if (result?.state === "error" ? !shown.length : !shown.some(({ update }) => !("checkedAt" in update) || !update.checkedAt)) missing++;
  }
  return { gaps: { missing, notPulled }, hidden };
}

export function mapStack(row: ProjectRow, hostId: string, containers: ContainerInfo[], inventory: InventoryObservation): Stack {
  if (!representableId(row?.id) || typeof row.name !== "string" || !row.name || typeof row.status !== "string") throw new Error("inventory.invalid-project");
  if (row.updateInfo) checkResult(row.updateInfo);
  const members = containers.filter((item) => item.stackId === inventoryId(hostId, row.id));
  // Missing or unowned inventory cannot disprove explicit backend membership.
  // Only a concrete conflicting web owner excludes a runtime entry.
  const runtimeServices = row.runtimeServices?.filter((runtime) => {
    const id = runtime.containerId;
    return !id || !containers.some((item) => item.id === inventoryId(hostId, id) && !!item.stackId && item.stackId !== inventoryId(hostId, row.id));
  });
  const observed = runtimeServices?.length ? runtimeServices : members.map((c) => ({ name: c.serviceName ?? c.name, image: `${c.image.repository}:${c.image.tag}`, status: c.state, health: c.health, containerId: splitInventoryId(c.id)[1], containerName: c.name }));
  const mapped: Service[] = observed.map((runtime) => {
    const container = members.find((item) => item.id === inventoryId(hostId, runtime.containerId || "absent"));
    const common = { name: runtime.name, ...(runtime.status === "not-created" ? { containersRemoved: true } : runtime.containerId ? { containerId: inventoryId(hostId, runtime.containerId), ...((runtime.containerName || container?.name) ? { containerName: runtime.containerName || container!.name } : {}) } : {}), state: state(runtime.status), health: runtime.health === "healthy" || runtime.health === "unhealthy" || runtime.health === "starting" ? runtime.health : container?.health ?? "none",
      ports: container?.ports ?? [], networks: container?.networks ?? [], restartPolicy: container?.restartPolicy ?? "", memLimitMb: container?.memLimitMb ?? 0, restarts24h: 0 } as const;
    // A service with `build:` and no `image:` that was never created has no image and no container. The project list
    // reports "not-created" for a stack without containers; the runtime detail does so per service once absence is
    // confirmed, otherwise "stopped" (#600, #767).
    if (!runtime.image && !runtime.containerId) return { ...common, image: { repository: "", tag: "" }, buildOnly: true as const, update: { state: "local" as const, current: { repository: "", tag: "" } } };
    const image = { ...imageVersion(runtime.image), ...(container?.image.deployed ? { deployed: container.image.deployed } : {}) };
    return { ...common, image,
      update: { ...mapUpdateInfo(row.updateInfo?.serviceUpdates?.[runtime.name] ? (sameImageReference(row.updateInfo.serviceUpdates[runtime.name]!.imageRef, runtime.image) ? row.updateInfo.serviceUpdates[runtime.name]?.updateInfo : undefined) : imageReferenceValue(row.updateInfo?.updateInfoByRef, runtime.image), image, runtime.image, inventory.stale), ...(row.updateInfo?.serviceUpdates?.[runtime.name]?.runningImageRefs?.length ? { runningImageRefs: row.updateInfo.serviceUpdates[runtime.name]!.runningImageRefs ?? undefined, runningImageRefsTruncated: row.updateInfo.serviceUpdates[runtime.name]!.runningImageRefsTruncated, ...(HEX64.test(row.updateInfo.serviceUpdates[runtime.name]!.runningImageRefsDigest ?? "") ? { runningImageRefsDigest: row.updateInfo.serviceUpdates[runtime.name]!.runningImageRefsDigest } : {}), definitionImage: row.updateInfo.serviceUpdates[runtime.name]!.imageRef, ...(row.updateInfo.serviceUpdates[runtime.name]!.definitionBuildHint ? { definitionBuildHint: true } : {}) } : {}) } };
  });
  const checks = row.updateInfo && updateGaps(row.updateInfo, mapped, observed.map(({ image }) => image));
  const services = checks?.hidden ? mapped.map((service) => service.buildOnly ? service : { ...service, update: { ...service.update, incomplete: true } }) : mapped;
  const url = stackAddress(row.urls);
  // Without deploy history the newest container creation of the services is the last deploy.
  const lastDeployAt = services.flatMap((s) => (s.image.deployed ? [s.image.deployed] : [])).sort().at(-1);
  const role = members.map((item) => systemRole(item.dockerLabels)).find((value) => value !== undefined);
  return { hasBuildDirective: row.hasBuildDirective === true, ...(Array.isArray(row.buildServices) && row.buildServices.length ? { buildServices: row.buildServices.filter((name): name is string => typeof name === "string").slice(0, 64) } : {}), id: inventoryId(hostId, row.id), hostId, name: row.name, ...(url ? { url } : {}), path: row.path, definitionHint: row.definitionHint, definitionReason: row.definitionReason, definitionFile: safeRuntimeFile(row.definitionFile) ? row.definitionFile : undefined, definitionVariable: safeVariable(row.definitionVariable), composeNamePeers: safePeers(row.composeNamePeers), ...(typeof row.composeProjectName === "string" && row.composeProjectName ? { composeName: row.composeProjectName } : {}), reportedStatus: row.status, serviceCount: row.serviceCount, runningCount: row.runningCount, deployHistoryUnavailable: true, ...(lastDeployAt ? { lastDeployAt } : {}), labels: (row.tags ?? []).map((tag) => tag.name), services, ...(checks ? { updateGaps: checks.gaps } : {}), autoUpdate: { mode: "check" }, inventory, ...driftUnavailable(row.updateInfo?.driftUnavailable),
    ...(role ? { dockerLabels: { [SYSTEM_LABEL]: role } } : {}) };
}

const HEX64 = /^[a-f0-9]{64}$/;
// A malformed drift-unavailable detail is dropped: without a valid digest nothing can be confirmed.
function driftUnavailable(value: DriftUnavailable | undefined): { driftUnavailable?: DriftUnavailable } {
  if (!value || !HEX64.test(value.digest) || !["compose-file", "baseline", "containers"].includes(value.reason)) return {};
  return { driftUnavailable: { reason: value.reason, digest: value.digest, ...(safeRuntimeFile(value.file) ? { file: value.file } : {}) } };
}
const VARIABLE = /^[A-Za-z_][A-Za-z0-9_]{0,127}$/;
function safeVariable(value: string | undefined) {
  return value !== undefined && VARIABLE.test(value) ? value : undefined;
}
function safePeers(value: string[] | null | undefined) {
  const peers = (value ?? []).filter((name) => typeof name === "string" && name.length > 0 && name.length <= 128).slice(0, 16);
  return peers.length > 0 ? peers : undefined;
}
