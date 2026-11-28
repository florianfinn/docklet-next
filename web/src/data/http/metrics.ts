// Source: docklet-next/issues/83
// Revision: b15b60e94f1b0bd361d32a03477fdf82647ad108
// Retrieved: 2026-10-17
// License: Apache-2.0
// Deviations: Existing per-host stats streams with retained observations. M23 #428 #389: identity-owned scope retention, independent recovery reasons, metrics lifetime and automatic inventory refresh tags. Hub treated as a system workload like the agent. M37 #582: shared history cap.

import { systemRole } from "@/domain/system";
import { METRICS_HISTORY_SAMPLES, type Host, type HostMetrics, type InventoryObservation, type MetricsSnapshot } from "@/domain/model";
import { inventoryId, mapContainer } from "./inventory-mapping";
import { createInventoryTransport, inventoryFailure } from "./inventory-transport";
import { rowCollector, withUnreadable } from "./row-isolation";

export interface MetricsSocket {
  onmessage: ((event: MessageEvent) => void) | null;
  onclose: ((event: CloseEvent) => void) | null;
  onerror: ((event: Event) => void) | null;
  close(): void;
}
export function mapHostMetrics(value: unknown, hostId: string, previous?: HostMetrics): HostMetrics {
  const r = value as Record<string, unknown> | null;
  const number = (key: string) => {
    const n = r?.[key];
    if (typeof n !== "number" || !Number.isFinite(n) || n < 0) throw new Error("metrics.invalid-sample");
    return n;
  };
  const cpu = number("cpuUsage"), used = number("memoryUsage"), total = number("memoryTotal"), cores = number("cpuCount");
  if (!total || !cores || cpu > 100 || used > total) throw new Error("metrics.invalid-sample");
  const mem = used / total * 100;
  const diskTotal = r?.diskTotal == null ? 0 : number("diskTotal");
  const diskUsed = r?.diskUsage == null ? 0 : number("diskUsage");
  if (diskUsed > diskTotal) throw new Error("metrics.invalid-sample");
  return { hostId, cpu, mem, disk: diskTotal ? diskUsed / diskTotal * 100 : 0, diskUnavailable: !diskTotal,
    cpuCores: cores, memTotalGb: total / 1024 ** 3, diskTotalGb: diskTotal / 1024 ** 3,
    cpuHistory: [...previous?.cpuHistory ?? [], cpu].slice(-METRICS_HISTORY_SAMPLES), memHistory: [...previous?.memHistory ?? [], mem].slice(-METRICS_HISTORY_SAMPLES), inventory: { stale: false, observedAt: new Date().toISOString() } };
}

/** How long an online host's stats socket may stay silent before its metrics count as unavailable. */
export const METRICS_FIRST_SAMPLE_MS = 10_000;

export function createMetricsReader(baseUrl: string, fetcher: typeof fetch, listHosts: () => Promise<Host[]>, requireCapability: (op: string) => Promise<void>, socketFactory: (url: string) => MetricsSocket, onState: (hostId: string, state: InventoryObservation) => void, checkIdentity: () => Promise<boolean> = async () => true, admit: () => Promise<void> = async () => {}) {
  const retained: Record<string, HostMetrics> = {};
  const containers: MetricsSnapshot["containers"] = {};
  const listeners = new Set<(snapshot: MetricsSnapshot) => void>();
  const sockets = new Map<string, MetricsSocket>();
  // Online hosts without a first sample: the socket failed or stayed silent past the first-sample wait.
  const unavailable = new Set<string>();
  const firstSampleTimers = new Map<string, ReturnType<typeof setTimeout>>();
  const clearFirstSample = (id: string) => { clearTimeout(firstSampleTimers.get(id)); firstSampleTimers.delete(id); };
  const { list } = createInventoryTransport(baseUrl, fetcher, (hostId, state) => { if (state.stale) { stale(hostId, state.reason); emit(); } });
  let timer: ReturnType<typeof setTimeout> | undefined;
  let generation = 0;
  let authenticated = true;
  let lifetime = new AbortController();
  function stop() {
    ++generation; lifetime.abort(); lifetime = new AbortController();
    if (timer) clearTimeout(timer); timer = undefined;
    for (const socket of sockets.values()) socket.close(); sockets.clear();
    for (const id of [...firstSampleTimers.keys()]) clearFirstSample(id);
  }
  function visibilityChanged() {
    if (document.hidden) stop();
    else if (authenticated && listeners.size) void refresh(generation);
  }
  function emit() {
    const snapshot: MetricsSnapshot = { at: new Date().toISOString(), simulated: false, hosts: { ...retained }, containers: { ...containers }, unavailable: [...unavailable] };
    listeners.forEach((push) => push(snapshot));
  }
  function stale(id: string, reason: InventoryObservation["reason"] = "agent.unavailable") {
    const old = retained[id];
    if (old) retained[id] = { ...old, inventory: { ...old.inventory, stale: true, reason } };
  }
  function report(error: unknown) { window.dispatchEvent(new CustomEvent("docklet:adapter-error", { detail: error })); }
  async function refresh(current: number) {
    const signal = lifetime.signal;
    if (document.hidden || signal.aborted) return;
    try {
      await requireCapability("subscribeMetrics");
      if (current !== generation || !authenticated) return;
      const hosts = await listHosts();
      // Socket handshakes below follow the session's logout admission; nothing is awaited between it and them.
      await admit();
      if (current !== generation) return;
      const ids = new Set(hosts.map((h) => h.id));
      for (const id of Object.keys(retained)) if (!ids.has(id)) delete retained[id];
      for (const id of Object.keys(containers)) if (!ids.has(id.split("~")[0]!)) delete containers[id];
      for (const [id, socket] of sockets) if (!ids.has(id)) { sockets.delete(id); socket.close(); }
      for (const id of [...unavailable]) if (!hosts.some((h) => h.id === id && h.status === "online")) unavailable.delete(id);
      for (const h of hosts) {
        if (h.status !== "online") {
          stale(h.id, h.inventory?.reason ?? (h.status === "update-required" ? "agent.update-required" : h.status === "token-rejected" ? "agent.invalid-token" : "agent.unavailable"));
          const socket = sockets.get(h.id); sockets.delete(h.id); socket?.close();
          continue;
        }
        if (!sockets.has(h.id)) {
          const url = new URL(`${baseUrl}/environments/${encodeURIComponent(h.id)}/ws/system/stats`, window.location.href);
          url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
          const socket = socketFactory(url.href);
          sockets.set(h.id, socket);
          // Every new socket owes a first sample: a retained sample stays shown meanwhile and turns
          // stale when the socket stays silent; without one the host counts as unavailable.
          clearFirstSample(h.id);
          firstSampleTimers.set(h.id, setTimeout(() => {
            firstSampleTimers.delete(h.id);
            if (current !== generation || sockets.get(h.id) !== socket) return;
            // An already stale sample keeps its known reason.
            if (!retained[h.id]) unavailable.add(h.id); else if (!retained[h.id]!.inventory?.stale) stale(h.id);
            emit();
          }, METRICS_FIRST_SAMPLE_MS));
          socket.onmessage = (event) => {
            if (current !== generation || sockets.get(h.id) !== socket) return;
            clearFirstSample(h.id);
            try { retained[h.id] = mapHostMetrics(JSON.parse(String(event.data)), h.id, retained[h.id]); unavailable.delete(h.id); emit(); }
            catch (error) { const state = inventoryFailure(h.id, error); stale(h.id, state.reason); if (!retained[h.id]) unavailable.add(h.id); onState(h.id, state); emit(); }
          };
          socket.onclose = socket.onerror = () => {
            if (current !== generation || sockets.get(h.id) !== socket) return;
            sockets.delete(h.id); socket.close(); stale(h.id); clearFirstSample(h.id);
            if (!retained[h.id]) unavailable.add(h.id);
            emit();
            void checkIdentity().catch(() => undefined);
          };
        }
      }
      emit();
      await Promise.all(hosts.filter((h) => h.status === "online").map(async (h) => {
        // Resource sorting asks the existing container read to collect real samples.
        try {
          const result = await list("list-containers", h.id, "containers", { sort: "cpuUsage" }, signal);
          if (current !== generation) return;
          const samples: MetricsSnapshot["containers"] = {};
          // The host's complete container list: a row that cannot be read is counted; a readable container
          // whose sample is invalid has no sample, like a container without one (#600).
          const containerRows = rowCollector("containers");
          containerRows.each(result.rows, (row) => {
            mapContainer(row, h.id, [], result.observation);
            const sample = row.resourceSample;
            if (!sample || systemRole(row.labels) !== undefined) return true;
            if (![sample.cpuPercent, sample.memoryUsageBytes].every((n) => typeof n === "number" && Number.isFinite(n) && n >= 0)) return true;
            samples[inventoryId(h.id, row.id)] = { cpu: sample.cpuPercent, memMb: sample.memoryUsageBytes / 1024 ** 2 };
            return true;
          });
          for (const id of Object.keys(containers)) if (id.startsWith(`${h.id}~`)) delete containers[id];
          Object.assign(containers, samples);
          onState(h.id, withUnreadable(result.observation, containerRows));
        } catch (error) {
          if (current !== generation) return;
          const state = inventoryFailure(h.id, error);
          for (const id of Object.keys(containers)) if (id.startsWith(`${h.id}~`)) delete containers[id];
          stale(h.id, state.reason); onState(h.id, state);
        }
      }));
      if (current === generation) emit();
    } catch (error) { if (current === generation) report(error); }
    finally { if (current === generation && listeners.size && !document.hidden && !signal.aborted) timer = setTimeout(() => void refresh(current), 5000); }
  }
  const subscribe = (push: (snapshot: MetricsSnapshot) => void) => {
    listeners.add(push);
    if (listeners.size === 1) {
      document.addEventListener("visibilitychange", visibilityChanged);
      if (authenticated) void refresh(++generation);
    }
    return () => {
      listeners.delete(push);
      if (listeners.size) return;
      document.removeEventListener("visibilitychange", visibilityChanged);
      // Ending the subscription says nothing about the hosts; retained values keep their state.
      stop();
    };
  };
  return Object.assign(subscribe, { reset(active: boolean, retain = false) {
  stop(); authenticated = active;
  if (!retain) { for (const id of Object.keys(retained)) delete retained[id]; for (const id of Object.keys(containers)) delete containers[id]; unavailable.clear(); }
  emit();
  if (active && listeners.size) void refresh(generation);
  } });
}
