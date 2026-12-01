// Source: docklet-next/docs/design/runtime-history.md
// Revision: 14e11ba9c022d57c29bd36c8ed24780763327d0c
// Retrieved: 2026-11-03
// License: Apache-2.0
// Deviations: Original runtime history and profile preference transport for issues #335, #336, #337 and #339. M42 #635: container health read.

import type { components } from "@/api/generated/schema";
import type { ContainerHealthApi } from "@/domain/health";
import { HISTORY_BUCKETS, HISTORY_RANGES, type HostContainerHistory, type HistoryApi, type HistoryBucket, type HistoryRange, type HostCapacity, type RuntimeHistory } from "@/domain/history";
import { isUiSection, type UiPreferencesApi, type UiPreferencesDocument } from "@/domain/ui-preferences";
import { AdapterOutcomeError } from "../capability";
import type { CsrfClient } from "./csrf-client";
import { mapContainerHealth, type WireDetails } from "./container-health";
import { splitInventoryId } from "./inventory-mapping";

type WireHistory = components["schemas"]["HistoryResponse"];
type WireBucket = components["schemas"]["HistoryBucket"];
type WireCapacity = components["schemas"]["HistoryCapacity"];

/** Typed hub problems are plain `{code, status}`; enveloped errors carry the code under `data`. */
function failure(body: unknown, status?: number): AdapterOutcomeError {
  const envelope = body && typeof body === "object" ? body as Record<string, unknown> : {};
  const object = envelope.data && typeof envelope.data === "object" ? envelope.data as Record<string, unknown> : envelope;
  return new AdapterOutcomeError({ kind: "error", code: typeof object.code === "string" ? object.code : "http.error", status });
}

const value = (n: number | null | undefined) => (typeof n === "number" && Number.isFinite(n) ? n : undefined);
const average = (values: number[]) => (values.length ? values.reduce((n, v) => n + v, 0) / values.length : undefined);

function mapBucket(row: WireBucket, minutes: number): HistoryBucket {
  const start = Date.parse(row.start);
  if (!Number.isFinite(start) || !row.minutes) throw failure({ code: "history.invalid-response" });
  const cpuAvg = value(row.cpuAverage), cpuMax = value(row.cpuMax), memAvg = value(row.memoryAverage), memMax = value(row.memoryMax);
  return {
    start: row.start,
    end: new Date(start + minutes * 60_000).toISOString(),
    state: row.state,
    minutes: { running: row.minutes.running, unhealthy: row.minutes.unhealthy, down: row.minutes.down, stopped: row.minutes.stopped },
    ...(row.partial ? { partial: true } : {}),
    ...(cpuAvg === undefined ? {} : { cpuAvg }),
    ...(cpuMax === undefined ? {} : { cpuMax }),
    ...(memAvg === undefined ? {} : { memAvg }),
    ...(memMax === undefined ? {} : { memMax }),
    ...(row.memoryLimit > 0 ? { memLimit: row.memoryLimit } : {}),
    ...(row.state === "down" || row.state === "stopped" ? { exitCode: row.exitCode } : {}),
  };
}

/** Maps a hub history response; aggregates cover buckets with a measurement, traffic sums the per-bucket deltas. */
export function mapHistory(wire: WireHistory, range: HistoryRange): RuntimeHistory {
  if (!wire || wire.range !== range || !HISTORY_RANGES.includes(wire.range)) throw failure({ code: "history.invalid-response" });
  const rows = wire.buckets ?? [];
  const buckets = rows.map((row) => mapBucket(row, HISTORY_BUCKETS[range].minutes));
  const measured = buckets.filter((b) => b.cpuAvg !== undefined);
  const memory = buckets.filter((b) => b.memAvg !== undefined);
  const peak = (values: (number | undefined)[]) => { const known = values.filter((v): v is number => v !== undefined); return known.length ? Math.max(...known) : undefined; };
  const sum = (key: "networkRx" | "networkTx" | "blockRead" | "blockWrite") => rows.reduce((n, row) => n + (value(row[key]) ?? 0), 0);
  const uptime = value(wire.uptimePercent);
  return {
    range,
    buckets,
    uptimePercent: uptime ?? null,
    ...(measured.length ? { cpuAvg: average(measured.map((b) => b.cpuAvg!)), cpuMax: peak(measured.map((b) => b.cpuMax ?? b.cpuAvg)), cpuNow: measured.at(-1)!.cpuAvg } : {}),
    ...(memory.length ? { memAvg: average(memory.map((b) => b.memAvg!)), memMax: peak(memory.map((b) => b.memMax ?? b.memAvg)) } : {}),
    ...(buckets.findLast((b) => b.memLimit)?.memLimit ? { memLimit: buckets.findLast((b) => b.memLimit)!.memLimit } : {}),
    totals: { netRx: sum("networkRx"), netTx: sum("networkTx"), diskRead: sum("blockRead"), diskWrite: sum("blockWrite") },
  };
}

/** Capacity keeps the hub's growth estimate; the line uses the 30-day buckets measured on the current disk source. */
export function mapCapacity(wire: WireCapacity): HostCapacity {
  if (!wire?.hostId || !Number.isFinite(wire.totalBytes) || !Number.isFinite(wire.usedBytes)) throw failure({ code: "history.invalid-response" });
  const growth = value(wire.growthBytesPerDay), days = value(wire.daysUntilFull);
  const minutes = HISTORY_BUCKETS["30d"].minutes;
  const buckets = (wire.history?.buckets ?? []).filter((row) => Number.isFinite(Date.parse(row.start)));
  const series = buckets
    .filter((row) => row.diskTotal > 0 && row.diskSource === wire.diskSource)
    .map((row) => ({ at: new Date(Date.parse(row.start) + minutes * 60_000).toISOString(), used: row.diskUsed }));
  const domain = buckets.length ? { start: new Date(Date.parse(buckets[0]!.start)).toISOString(), end: new Date(Date.parse(buckets.at(-1)!.start) + minutes * 60_000).toISOString() } : undefined;
  return {
    hostId: wire.hostId,
    diskTotal: wire.totalBytes,
    diskUsed: wire.usedBytes,
    ...(!wire.growthUnavailable && growth !== undefined ? { growthPerDay: growth } : {}),
    ...(!wire.growthUnavailable && days !== undefined ? { daysUntilFull: days } : {}),
    series,
    ...(domain ? { domain } : {}),
    ...(wire.diskSource ? { diskSource: wire.diskSource } : {}),
  };
}

/** Validate the external lane response before it reaches the timeline. */
export function mapHostContainerHistory(input: unknown, hostId: string, range: HistoryRange): HostContainerHistory {
  const invalid = () => failure({ code: "history.invalid-response" });
  if (!input || typeof input !== "object") throw invalid();
  const wire = input as components["schemas"]["HistoryHostContainers"];
  if (wire.hostId !== hostId || wire.range !== range || typeof wire.truncated !== "boolean" || (wire.containers !== null && !Array.isArray(wire.containers))) throw invalid();
  const minutes = HISTORY_BUCKETS[range].minutes;
  const containers = (wire.containers ?? []).map((lane) => {
    if (!lane || typeof lane.name !== "string" || !lane.name || !Array.isArray(lane.buckets)) throw invalid();
    const buckets = lane.buckets.map((row): HistoryBucket => {
      if (!row || typeof row.start !== "string" || !Number.isFinite(Date.parse(row.start)) || !["running", "unhealthy", "down", "stopped", "nodata"].includes(row.state) || !row.minutes || !["running", "unhealthy", "down", "stopped"].every((key) => { const n = row.minutes[key as keyof typeof row.minutes]; return typeof n === "number" && Number.isFinite(n) && n >= 0; }) || !Number.isInteger(row.exitCode)) throw invalid();
      return { ...row, end: new Date(Date.parse(row.start) + minutes * 60_000).toISOString() };
    });
    return { name: lane.name, buckets };
  });
  return { hostId, range, truncated: wire.truncated, containers };
}

function mapDocument(wire: components["schemas"]["PreferencesDocument"]): UiPreferencesDocument {
  if (!wire || !Number.isInteger(wire.revision) || !wire.sections || typeof wire.sections !== "object") throw failure({ code: "preferences.invalid-response" });
  // Unknown sections from a newer hub stay on the server; the web only reads its own.
  return { revision: wire.revision, sections: Object.fromEntries(Object.entries(wire.sections).filter(([key]) => isUiSection(key))) };
}

async function requestEnvelope<T>(client: CsrfClient, url: string, init: RequestInit = {}) {
  let response: Response;
  try {
    response = await client.fetch(url, { credentials: "same-origin", cache: "no-store", ...init, headers: { Accept: "application/json", ...(init.body ? { "Content-Type": "application/json" } : {}) } });
  } catch (error) { if (error instanceof DOMException && error.name === "AbortError") throw error; throw failure(null); }
  let body: unknown;
  try { body = await response.json(); } catch { throw failure(null, response.status); }
  if (!response.ok) throw failure(body, response.status);
  const envelope = body as { success?: unknown; data?: unknown };
  if (envelope?.success !== true || !("data" in envelope)) throw failure({ code: "history.invalid-response" }, response.status);
  return { data: envelope.data as T, response };
}

async function request<T>(client: CsrfClient, url: string, init?: RequestInit): Promise<T> {
  return (await requestEnvelope<T>(client, url, init)).data;
}

/** History and current health share the hub's enveloped container reads. */
export function createHttpHistory(baseUrl: string, client: CsrfClient): HistoryApi & ContainerHealthApi {
  const host = (id: string) => `${baseUrl}/environments/${encodeURIComponent(id)}`;
  return {
    async getHostContainerHistory(hostId, range) {
      return mapHostContainerHistory(await request(client, `${host(hostId)}/history/containers?range=${range}`), hostId, range);
    },
    async getContainerHistory({ hostId, name }, range) {
      return mapHistory(await request<WireHistory>(client, `${host(hostId)}/containers/${encodeURIComponent(name)}/history?range=${range}`), range);
    },
    async getContainerHealth(containerId) {
      const [hostId, raw] = splitInventoryId(containerId);
      const { data: details, response } = await requestEnvelope<WireDetails>(client, `${host(hostId)}/containers/${encodeURIComponent(raw)}`);
      // A recreated container answers under a new id; its health belongs to another container.
      if (details.id !== raw) throw new AdapterOutcomeError({ kind: "error", code: "update.target-changed" });
      return mapContainerHealth(containerId, details, response.headers.has("X-Docklet-Host-Reason"));
    },
    async getStackHistory(stackId, range) {
      const [hostId, projectId] = splitInventoryId(stackId);
      return mapHistory(await request<WireHistory>(client, `${host(hostId)}/projects/${encodeURIComponent(projectId)}/history?range=${range}`), range);
    },
    async getCapacity() {
      const rows = await request<WireCapacity[] | null>(client, `${baseUrl}/history/capacity`);
      return (rows ?? []).map(mapCapacity);
    },
  };
}

/** `owner` is the signal of the current identity; requests started under it never dispatch for a later one. */
export function createHttpUiPreferences(baseUrl: string, client: CsrfClient, owner: () => AbortSignal | undefined = () => undefined): UiPreferencesApi {
  return {
    async getUiPreferences() {
      return mapDocument(await request(client, `${baseUrl}/auth/me/ui-preferences`, { signal: owner() }));
    },
    async putUiPreference(section, sectionValue) {
      return mapDocument(await request(client, `${baseUrl}/auth/me/ui-preferences/${encodeURIComponent(section)}`, { method: "PUT", body: JSON.stringify({ value: sectionValue }), signal: owner() }));
    },
  };
}
