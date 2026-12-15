import { normalizeDockerReference } from "@/domain/docker-reference";
import type { HostCapacity } from "@/domain/history";
import { hasUpdate } from "@/domain/updates";
import type { ActionRun, ContainerInfo, Host, HostMetrics, ScannedImage, Stack, Tone } from "@/domain/model";

import { fleetState } from "./fleet-status";

export type AttentionKind = "unhealthy" | "offline" | "runtimeFailed" | "failed" | "critical" | "major" | "disk" | "unknownOrigin";

export interface AttentionItem {
  id: string;
  kind: AttentionKind;
  tone: Tone;
  /** Higher sorts first. */
  weight: number;
  hostId?: string;
  stackId?: string;
  service?: string;
  containerId?: string;
  runId?: string;
  restorePointId?: string;
  values: Record<string, string | number>;
}

interface Input {
  hosts: Host[];
  stacks: Stack[];
  containers: ContainerInfo[];
  runs: ActionRun[];
  images: ScannedImage[];
  metrics: Record<string, HostMetrics> | undefined;
  /** Disk trend per host; without it only the fill level raises a disk item. */
  capacity?: HostCapacity[];
  now: number;
}

const DAY = 86_400_000;

/** Ranks what needs an operator now; every item maps to one direct action. */
export function attentionItems({ hosts, stacks, containers, runs, images, metrics, capacity, now }: Input): AttentionItem[] {
  const out: AttentionItem[] = [];
  const offline = new Set(hosts.filter((h) => h.status === "offline").map((h) => h.id));
  for (const s of stacks) {
    if (offline.has(s.hostId)) continue;
    for (const svc of s.services) {
      if (svc.health === "unhealthy") {
        out.push({ id: `u-${s.id}-${svc.name}`, kind: "unhealthy", tone: "err", weight: 100 + svc.restarts24h, hostId: s.hostId, stackId: s.id, service: svc.name, values: { name: svc.name, stack: s.name, restarts: svc.restarts24h } });
      }
      if (svc.update.state === "version" && svc.update.level === "major") {
        out.push({
          id: `m-${s.id}-${svc.name}`,
          kind: "major",
          tone: "orange",
          weight: 40,
          hostId: s.hostId,
          stackId: s.id,
          service: svc.name,
          values: { name: svc.name, current: svc.update.current.version ?? svc.update.current.tag, latest: svc.update.latest.version ?? svc.update.latest.tag },
        });
      }
    }
  }
  for (const h of hosts) {
    if (h.status === "offline") {
      const known = containers.filter((c) => c.hostId === h.id).length;
      out.push({ id: `o-${h.id}`, kind: "offline", tone: "err", weight: 90, hostId: h.id, values: { name: h.name, time: h.lastSeen, containers: known } });
    }
    const m = metrics?.[h.id];
    if (m && h.status === "online") {
      const runway = capacity?.find((c) => c.hostId === h.id)?.daysUntilFull;
      const days = runway === undefined ? Infinity : Math.round(runway);
      if (m.disk >= 80 || days < 60) out.push({ id: `d-${h.id}`, kind: "disk", tone: days < 30 ? "err" : "warn", weight: days < 30 ? 70 : 35, hostId: h.id, values: { host: h.name, percent: Math.round(m.disk), days: Number.isFinite(days) ? days : 999 } });
    }
  }
  const latestPerStack = new Map<string, ActionRun>();
  for (const r of runs) {
    if (!r.stackId || r.status === "running") continue;
    const prev = latestPerStack.get(r.stackId);
    if (!prev || r.startedAt > prev.startedAt) latestPerStack.set(r.stackId, r);
  }
  for (const r of latestPerStack.values()) {
    if (r.status === "failed" && now - new Date(r.startedAt).getTime() < DAY) {
      out.push({ id: `f-${r.id}`, kind: "failed", tone: "err", weight: 80, hostId: r.hostId, stackId: r.stackId, runId: r.id, restorePointId: r.restorePointId, values: { title: r.title } });
    }
  }
  const byRef = new Map<string, { ref: string; count: number; image: ScannedImage }>();
  for (const image of images) if (!image.unavailable && !!image.scannedAt && image.counts.critical + image.counts.high > 0) {
    const key = normalizeDockerReference(image.ref) ?? `${image.hostId}:${image.ref}`;
    const previous = byRef.get(key);
    byRef.set(key, { ref: previous?.ref ?? image.ref, count: (previous?.count ?? 0) + image.counts.critical + image.counts.high, image: previous?.image ?? image });
  }
  for (const [key, { ref, count, image }] of byRef) {
    out.push({ id: `c-${key}`, kind: "critical", tone: "warn", weight: 30, hostId: image.hostId, stackId: image.stackId, values: { image: ref.split("/").pop() ?? ref, count } });
  }
  // A crashed container is a problem of its own, read exactly as the ring reads it (current incarnation, reachable host; #860).
  const hostById = new Map(hosts.map((h) => [h.id, h]));
  for (const c of containers) {
    const host = hostById.get(c.hostId);
    // Only containers the ring draws: stack members and the origin groups outside Compose (AUTO-4).
    if (host && (c.stackId || c.origin !== "compose") && fleetState(c, host) === "down") out.push({ id: `r-${c.id}`, kind: "runtimeFailed", tone: "err", weight: 85, hostId: c.hostId, stackId: c.stackId, containerId: c.id, values: { name: c.name, host: host.name } });
  }
  for (const c of containers) {
    if (c.origin === "unknown" && !offline.has(c.hostId)) out.push({ id: `x-${c.id}`, kind: "unknownOrigin", tone: "info", weight: 20, hostId: c.hostId, containerId: c.id, values: { name: c.name } });
  }
  return out.sort((a, b) => b.weight - a.weight);
}

/** Items the situation headline counts; security findings have their own chip so they never mask outages or updates. */
export function headlineItems(attention: readonly AttentionItem[]): AttentionItem[] {
  return attention.filter((a) => a.kind !== "critical");
}

/**
 * Pending updates of stack services and non-Compose containers. The chip opens the list
 * that holds them: filtered stacks first, else containers sorted by update.
 */
export function updatesSummary(stacks: readonly Stack[], containers: readonly ContainerInfo[]): { count: number; href: string } {
  const inStacks = stacks.reduce((n, s) => n + s.services.filter((x) => hasUpdate(x.update)).length, 0);
  const count = inStacks + containers.filter((c) => c.origin !== "compose" && hasUpdate(c.update)).length;
  return { count, href: inStacks ? "/stacks?status=updates" : count ? "/containers?sort=update" : "/stacks" };
}
