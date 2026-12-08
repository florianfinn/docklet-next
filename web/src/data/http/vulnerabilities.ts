// Source: docklet-next/docs/design/vulnerability-scanning.md
// Revision: cf5aa27a8ca449d95c66dcd253f7a1a2e114f0f5
// Retrieved: 2026-10-27
// License: Apache-2.0
// Deviations: Original live vulnerability UI and contract regressions for issue #262. M20 #360: web hardening step (#359 #24 #175 #177 #383 #421 #271). D4 #271: fair physical host reads and result-local recovery. C2 #271: recover transient stale-success host batches without discarding snapshot rows. M23 #389: security fan-out reads are skippable background reads. M37 #584: truthful activity titles, host targets and scan counts. M39 #612: terminal run summary with the progress read.

import { freshFrom } from "../refresh-owner";
import { inventoryRecovery } from "../inventory-recovery";
import { hostReadDeadline, inventoryReadBudget } from "./host-read-deadline";

import { CancelledError, isCancelledError } from "@tanstack/react-query";
import type { DockletAdapter } from "../adapter";
import { AdapterOutcomeError, unavailable, type CapabilityDescriptor, type ResourceRef } from "../capability";
import type { DockerImage } from "@/domain/images";
import { imageReference } from "@/domain/images";
import { imageWorkloads } from "@/domain/security-workloads";
import type { ActiveScannedImage, Finding, Host, InventoryObservation, ScannedImage, SecurityOverview } from "@/domain/model";
import { ScanAdmissionError, type ScanAdmission } from "@/domain/security";
import { splitInventoryId } from "./inventory-mapping";
import { array, choice, count, counts, finding, id, invalid, object, run, string, summaries } from "./vulnerability-decoders";
import { createSecuritySettings, settingsValues } from "./security-settings";
import { createScanRunSummaries, scanRunSummary } from "./vulnerability-runs";
import { vulnerabilityTransport, VulnerabilityFailure } from "./vulnerability-transport";
import type { CsrfClient } from "./csrf-client";

interface Options {
  baseUrl: string; client: CsrfClient; generation: () => number; registration: () => string | undefined;
  capability: (op: string, ref: ResourceRef) => Promise<CapabilityDescriptor>;
  hosts: () => Promise<Host[]>; images: (hostId: string, signal: AbortSignal) => Promise<{ images: DockerImage[]; inventory: InventoryObservation }>;
  changed: () => void; accepted: (host: string, activity: string) => void;
}
const empty = () => ({ critical: 0, high: 0, medium: 0, low: 0, unknown: 0 });
function errorCode(error: unknown): string {
  if (error instanceof VulnerabilityFailure) return error.code;
  if (error instanceof AdapterOutcomeError) {
    if (error.outcome.kind === "not-available") return error.outcome.reasonCode;
    if ("code" in error.outcome) return error.outcome.code;
  }
  return "vulnerability.read-unavailable";
}

const securityDeadline = hostReadDeadline(30_000, "vulnerability.read-timeout");
/** A host's active counts; an image without a completed scan has no counts to show yet. */
function activeImages(hostId: string, body: unknown): ActiveScannedImage[] {
  const rows = object(object(body).data).images;
  return (rows === null ? [] : array(rows)).map((value) => {
    const row = object(value);
    const scannedAt = row.lastCompletedScanAt === null ? "" : string(row.lastCompletedScanAt, 64);
    if (typeof row.inUse !== "boolean") invalid();
    return { id: id(row.imageId), hostId, inUse: row.inUse as boolean, counts: counts(row.summary), scannedAt };
  });
}

/** Durable run counters are the scan progress producer; activity progress is not populated. */
export async function readScanProgress(request: ReturnType<typeof vulnerabilityTransport>, host: string, activity: string, signal?: AbortSignal) {
  const raw = object(await request(`/environments/${encodeURIComponent(host)}/vulnerabilities/runs/${encodeURIComponent(activity)}`, "GET", undefined, true, signal)).data;
  const r = run(raw);
  if (r.activityId !== activity || r.environmentId !== "0") invalid();
  const done = r.scanned + r.failed + r.skipped;
  // A running record has progress only; its result line follows once the run is terminal.
  return { targets: r.targets, done, failed: r.failed, ...(r.status === "running" ? {} : { summary: scanRunSummary(raw) }) };
}
/** Reads one stored candidate run; retention misses never borrow a newer run's counts. */
export async function readCandidateRun(request: ReturnType<typeof vulnerabilityTransport>, host: string, activityId: string, signal?: AbortSignal) {
  let body: unknown;
  try { body = await request(`/environments/${encodeURIComponent(host)}/vulnerabilities/candidates/runs/${encodeURIComponent(activityId)}`, "GET", undefined, true, signal); }
  catch (error) {
    // Counts are optional (result only): a missing run, or a host that cannot answer this read. A 1.4.0 Direct agent has
    // no such route (uncoded 404); the hub reports an Edge agent's refused command as a tunnel failure (502).
    const status = error instanceof VulnerabilityFailure ? error.status : error instanceof AdapterOutcomeError && error.outcome.kind === "error" ? error.outcome.status : undefined;
    if (error instanceof VulnerabilityFailure && error.code === "vulnerability.run-not-found") return undefined;
    if (status !== undefined && status >= 400 && status !== 401 && status !== 403) return undefined;
    throw error;
  }
  const r = object(object(body).data);
  if (r.activityId !== activityId) invalid();
  return { activityId: id(r.activityId), trigger: choice(r.trigger, ["manual", "automatic"]),
    status: choice(r.status, ["running", "completed", "partial", "failed", "cancelled", "interrupted"]),
    startedAt: string(r.startedAt, 64), completedAt: r.completedAt === undefined ? undefined : string(r.completedAt, 64),
    targets: count(r.targets), scanned: count(r.scanned), cached: count(r.cached), failed: count(r.failed), deferred: count(r.deferred) };
}

export function createVulnerabilities(o: Options): Pick<DockletAdapter, "getSecurity" | "getActiveSecurity" | "runScan" | "setScanEnabled" | "getScanSettings" | "saveScanSettings" | "cancelScan" | "getScanRunSummaries"> {
  const request = vulnerabilityTransport(o.baseUrl, o.client, o.generation);
  const settings = createSecuritySettings(request, o.capability, o.changed);
  async function require(operation: string, ref: ResourceRef) { const c = await o.capability(operation, ref); if (!c.available) throw unavailable(operation, ref, c.disabledReasonCode); }
  let retainedIdentity = o.generation(), latest = 0;
  let retained = new Map<string, ScannedImage[]>();
  let activeIdentity = o.generation(), activeLatest = 0;
  let activeRetained = new Map<string, ActiveScannedImage[]>();
  async function hostImages(host: Host, signal: AbortSignal, remember: (images: DockerImage[]) => void) {
    const [{ images, inventory }] = await Promise.all([
      o.images(host.id, signal).then((read) => { remember(read.images); return read; }),
      require("getSecurity", { kind: "host", id: host.id }),
    ]);
    signal.throwIfAborted();
    const local = images.filter((i) => i.hostId === host.id);
    const ids = local.map((i) => splitInventoryId(i.id)[1]);
    const base = `/environments/${encodeURIComponent(host.id)}`;
    const [batch, history] = await Promise.all([
      request(`${base}/images/vulnerabilities/summaries`, "POST", { imageIds: ids }, true, signal, true, "background"),
      request(`${base}/vulnerabilities/runs`, "GET", undefined, true, signal, true, "background"),
    ]);
    const summary = summaries(object(batch).data);
    const rows: ScannedImage[] = local.map((im) => {
      const s = summary.get(splitInventoryId(im.id)[1]);
      const usage = im.consumers.some((c) => c.state === "running") ? "running" : im.consumers.length ? "stopped" : "unused";
      return { id: im.id, ref: imageReference(im), hostId: host.id, stackId: im.consumers.find((c) => c.stackId)?.stackId, workloads: imageWorkloads(im.consumers), usage,
        status: s?.status ?? "pending", unavailable: !!im.inventory?.stale,
        code: s?.errorCode, platform: s?.scannedPlatform, counts: s?.summary ? counts(s.summary) : empty(), scannedAt: s?.completedAt ?? "" };
    });
    // One capped response avoids page cuts across changing exposure/intelligence scores.
    const findings: Finding[] = [];
    const localIds = new Set(ids);
    const page = object(await request(`${base}/vulnerabilities/all?limit=-1&sort=vulnerabilityId&order=asc&compact=true`, "GET", undefined, true, signal, true, "background"));
    const data = array(page.data), total = count(object(page.pagination).totalItems);
    if (data.length !== total) invalid();
    for (const raw of data) {
      const f = finding(raw, host.id);
      if (object(raw).ignored === true || !localIds.has(f.imageId!)) continue;
      findings.push(f);
    }
    // The full active finding list excludes ignores; raw batch summaries retain scan-time totals.
    for (const row of rows) if (!row.unavailable && row.scannedAt) {
      const active = empty();
      for (const f of findings) if (f.imageId === splitInventoryId(row.id!)[1]) active[f.severity]++;
      row.counts = active;
    }
    const historyRows = array(object(history).data, 30).map((raw) => {
      const r = run(raw);
      if (r.environmentId !== "0" || r.status === "running") invalid();
      return { id: r.activityId, hostId: host.id, at: r.startedAt, trigger: r.origin, status: r.status as Exclude<typeof r.status, "running">,
        sampled: r.status === "completed" || r.status === "partial" && r.scanned > 0, counts: counts(r) };
    });
    return { images: rows, findings, history: historyRows, inventory };
  }
  return {
    ...settings,
    ...createScanRunSummaries(o),
    async getSecurity(parent) {
      const budget = inventoryReadBudget(parent, "vulnerability.read-timeout");
      const identity = o.generation(), sequence = ++latest;
      if (retainedIdentity !== identity) { retained.clear(); retainedIdentity = identity; }
      const check = () => { if (identity !== o.generation() || sequence !== latest) throw new CancelledError(); };
      const { enabled, hosts } = await securityDeadline(async (signal) => {
        await require("getSecurity", { kind: "hub", id: "0" });
        check(); signal.throwIfAborted();
        // The settings and catalogue reads start after every change notified so far (refresh-owner `freshFrom`).
        freshFrom(parent);
        const values = settingsValues(await request("/environments/0/settings/public", "GET", undefined, false, signal));
        if (!["true", "false"].includes(values.featureVulnerabilityManagementEnabled ?? "")) invalid();
        const enabled = values.featureVulnerabilityManagementEnabled === "true";
        return { enabled, hosts: enabled ? await o.hosts() : [] };
      }, parent).catch((error: unknown) => { check(); throw error; });
      check();
      const recovery = inventoryRecovery();
      const result: SecurityOverview = { enabled, schedule: { mode: "manual" }, images: [], findings: [], history: [], unavailable: [] };
      if (!enabled) { retained.clear(); return result; }
      // Publish once after every bounded host batch settles; retain only the same host's rows.
      const batches = await Promise.all(hosts.map(async (host) => {
        let known: DockerImage[] = [];
        try {
          const { inventory, ...batch } = await budget((signal) => hostImages(host, signal, (rows) => { known = rows; }));
          check();
          // This batch's own inventory decides; the host catalogue may carry an older observation.
          const unavailable = inventory.stale || batch.images.some((i) => i.unavailable);
          recovery.observed(host, inventory);
          return { hostId: host.id, ...batch, code: unavailable ? "vulnerability.read-unavailable" : undefined };
        }
        catch (error) {
          check();
          if (isCancelledError(error)) throw error;
          recovery.failed(host, errorCode(error));
          const previous = retained.get(host.id);
          const images: ScannedImage[] = previous ?? known.map((i) => ({ id: i.id, ref: imageReference(i), hostId: host.id, workloads: imageWorkloads(i.consumers), usage: i.consumers.some((c) => c.state === "running") ? "running" : i.consumers.length ? "stopped" : "unused", counts: empty(), scannedAt: "" }));
          return { hostId: host.id, images: images.map((i) => ({ ...i, unavailable: true })), findings: [], history: [], code: errorCode(error) };
        }
      }));
      check();
      retained = new Map(batches.map((b) => [b.hostId, b.images]));
      result.unavailable = batches.flatMap((b) => b.code ? [{ hostId: b.hostId, code: b.code }] : []);
      result.images = batches.flatMap((b) => b.images); result.findings = batches.flatMap((b) => b.findings); result.history = batches.flatMap((b) => b.history);
      return recovery.result(result);
    },
    async getActiveSecurity(parent) {
      const budget = inventoryReadBudget(parent, "vulnerability.read-timeout");
      const identity = o.generation(), sequence = ++activeLatest;
      if (activeIdentity !== identity) { activeRetained = new Map(); activeIdentity = identity; }
      const check = () => { if (identity !== o.generation() || sequence !== activeLatest) throw new CancelledError(); };
      const { enabled, hosts } = await securityDeadline(async (signal) => {
        await require("getSecurity", { kind: "hub", id: "0" });
        check(); signal.throwIfAborted();
        // The settings and catalogue reads start after every change notified so far (refresh-owner `freshFrom`).
        freshFrom(parent);
        const values = settingsValues(await request("/environments/0/settings/public", "GET", undefined, false, signal));
        if (!["true", "false"].includes(values.featureVulnerabilityManagementEnabled ?? "")) invalid();
        const enabled = values.featureVulnerabilityManagementEnabled === "true";
        return { enabled, hosts: enabled ? await o.hosts() : [] };
      }, parent).catch((error: unknown) => { check(); throw error; });
      check();
      if (!enabled) { activeRetained = new Map(); return { enabled, images: [], unavailable: [] }; }
      // A transient failure of an online host schedules the query's recovery refetch, as for getSecurity.
      const recovery = inventoryRecovery();
      const batches = await Promise.all(hosts.map(async (host) => {
        try {
          const images = await budget(async (signal) => {
            await require("getSecurity", { kind: "host", id: host.id });
            return activeImages(host.id, await request(`/environments/${encodeURIComponent(host.id)}/images/vulnerabilities/active-summaries`, "POST", {}, true, signal, true, "background"));
          });
          check();
          return { hostId: host.id, images };
        } catch (error) {
          check();
          if (isCancelledError(error)) throw error;
          recovery.failed(host, errorCode(error));
          // The host's last counts stay visible as new objects, marked unavailable.
          return { hostId: host.id, images: (activeRetained.get(host.id) ?? []).map((i) => ({ ...i, unavailable: true })), code: errorCode(error) };
        }
      }));
      check();
      // Only a fresh answer replaces a host's retained counts; hosts no longer listed are forgotten.
      activeRetained = new Map(batches.map((b) => [b.hostId, b.code ? activeRetained.get(b.hostId) ?? [] : b.images]));
      return recovery.result({ enabled, images: batches.flatMap((b) => b.images), unavailable: batches.flatMap((b) => (b.code ? [{ hostId: b.hostId, code: b.code }] : [])) });
    },
    async runScan(input) {
      let selected: string[];
      let image: string | undefined;
      if (input?.imageId) { const [host, raw] = splitInventoryId(input.imageId); selected = [host]; image = raw; }
      else selected = [...(input?.hostIds?.length ? input.hostIds : (await o.hosts()).map((h) => h.id))];
      const admissions: ScanAdmission[] = await Promise.all(selected.map(async (hostId) => {
        const ref: ResourceRef = image ? { kind: "image", id: input!.imageId! } : { kind: "host", id: hostId };
        try {
          await require("runScan", ref);
          const path = `/environments/${encodeURIComponent(hostId)}/${image ? `images/${encodeURIComponent(image)}/vulnerabilities/scan` : "vulnerabilities/scan"}`;
          const accepted = object(object(await request(path, "POST", image ? { origin: "manual" } : { scope: "in-use", origin: "manual" })).data);
          const activityId = id(accepted.activityId); o.accepted(hostId, activityId);
          return { hostId, activityId };
        } catch (error) {
          if (isCancelledError(error)) throw error;
          if (error instanceof VulnerabilityFailure && error.code === "vulnerability.busy" && error.activityId) {
            o.accepted(hostId, error.activityId);
            return { hostId, activityId: error.activityId, busy: true };
          }
          return { hostId, code: errorCode(error) };
        }
      }));
      if (!admissions.length || admissions.some((a) => !a.activityId)) throw new ScanAdmissionError(admissions);
      return admissions[0]!.activityId!;
    },
    async cancelScan(hostId, activityId) {
      await require("cancelScan", { kind: "host", id: hostId });
      await request(`/environments/${encodeURIComponent(hostId)}/activities/${encodeURIComponent(activityId)}/cancel`, "POST");
      o.accepted(hostId, activityId);
    },
  };
}
