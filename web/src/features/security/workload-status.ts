// Source: docklet-next/issues/806
// Revision: 5503182fade1cbc4891bf62c30a595e1e157d2d5
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original running workload status and actionable occurrence ranking.

import type { Finding, Host, ScannedImage } from "@/domain/model";
import { workloadKey, type SecurityWorkload } from "@/domain/security-workloads";
import { findingIdentity, identityKey, imageIdentity } from "./finding-scope";

export const STATUS_TIERS = ["urgent", "high", "medium", "none"] as const;
export type StatusTier = typeof STATUS_TIERS[number];
export interface WorkloadStatus {
  workload: SecurityWorkload;
  tier: StatusTier;
  counts: Record<"urgent" | "high" | "medium", number>;
  exploited: boolean;
  partlyScanned: boolean;
}

function findingTier(f: Finding): Exclude<StatusTier, "none"> | undefined {
  if (!f.fixedIn) return;
  if (f.knownExploited || f.severity === "critical") return "urgent";
  if (f.severity === "high" || f.severity === "medium") return f.severity;
}

/** Only completed, readable scans of running members contribute; coverage gaps remain explicit. */
export function workloadStatus(images: readonly ScannedImage[], findings: readonly Finding[], hosts: ReadonlyMap<string, Host> = new Map()) {
  const byImage = new Map<string, Finding[]>();
  for (const f of findings) {
    const key = identityKey(f.hostId, findingIdentity(f));
    const list = byImage.get(key) ?? [];
    list.push(f); byImage.set(key, list);
  }
  const rows = new Map<string, WorkloadStatus & { scanned: boolean; seen: Set<string> }>();
  for (const image of images) {
    if (image.unavailable) continue;
    const identity = imageIdentity(image);
    for (const w of image.workloads ?? []) {
      if (!w.running) continue;
      const key = workloadKey(w);
      let row = rows.get(key);
      if (!row) {
        row = { workload: w, tier: "none", counts: { urgent: 0, high: 0, medium: 0 }, exploited: false, partlyScanned: false, scanned: false, seen: new Set() };
        rows.set(key, row);
      }
      if (!image.scannedAt) { row.partlyScanned = true; continue; }
      row.scanned = true;
      for (const f of identity ? byImage.get(identityKey(image.hostId, identity)) ?? [] : []) {
        const tier = findingTier(f);
        if (!tier) continue;
        const occurrence = JSON.stringify([f.hostId, findingIdentity(f), f.id, f.pkg, f.installed]);
        if (row.seen.has(occurrence)) continue;
        row.seen.add(occurrence);
        row.counts[tier]++;
        row.exploited ||= !!f.knownExploited;
        if (STATUS_TIERS.indexOf(tier) < STATUS_TIERS.indexOf(row.tier)) row.tier = tier;
      }
    }
  }
  const workloads: WorkloadStatus[] = [...rows.values()].filter((r) => r.scanned).map(({ workload, tier, counts, exploited, partlyScanned }) => ({ workload, tier, counts, exploited, partlyScanned }));
  const segments = { urgent: 0, high: 0, medium: 0, none: 0 };
  for (const row of workloads) segments[row.tier]++;
  const ranked = workloads.filter((r) => r.tier !== "none").sort((a, b) => {
    const tier = STATUS_TIERS.indexOf(a.tier) - STATUS_TIERS.indexOf(b.tier);
    if (tier) return tier;
    if (a.tier === "urgent" && a.exploited !== b.exploited) return Number(b.exploited) - Number(a.exploited);
    const count = (r: WorkloadStatus) => r.tier === "none" ? 0 : r.counts[r.tier];
    return count(b) - count(a)
      || (hosts.get(a.workload.hostId)?.name ?? a.workload.hostId).localeCompare(hosts.get(b.workload.hostId)?.name ?? b.workload.hostId)
      || a.workload.name.localeCompare(b.workload.name) || a.workload.id.localeCompare(b.workload.id);
  });
  // Running workloads without any completed scan stay out of N but are named, never read as "no fix needed".
  const unscanned = [...rows.values()].filter((r) => !r.scanned).length;
  return { total: workloads.length, segments, partlyScanned: workloads.filter((r) => r.partlyScanned).length, unscanned, ranked };
}
