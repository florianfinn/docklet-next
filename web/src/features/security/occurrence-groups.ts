// Source: docklet-next/issues/812
// Revision: 3141b24b01cae3b0ca23ea0a12e9f2d32163f353
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original #812 grouping of advisory occurrence containers by Docklet stack.

import type { AdvisoryOccurrence as Occurrence } from "@/data/vulnerability-advisory";
import type { SecurityWorkload } from "@/domain/security-workloads";

type OccurrenceContainer = Occurrence["containers"][number];
/** Containers of one Docklet stack share a group; every other container is its own group, in first-seen order. */
export function occurrenceGroups(hostId: string, list: readonly OccurrenceContainer[]) {
  const groups = new Map<string, { key: string; workload: SecurityWorkload; members: { c: OccurrenceContainer; container: SecurityWorkload }[] }>();
  for (const c of list) {
    const container: SecurityWorkload = { kind: "container", id: `${hostId}~${c.id}`, hostId, name: c.name, running: c.state === "running", ...(!c.projectId && c.project ? { project: c.project, service: c.service } : {}) };
    const key = c.projectId ? `stack:${c.projectId}` : `container:${c.id}`;
    const group = groups.get(key) ?? { key, workload: c.projectId ? { kind: "stack" as const, id: `${hostId}~${c.projectId}`, hostId, name: c.project ?? c.projectId, running: false } : container, members: [] };
    if (c.projectId) group.workload = { ...group.workload, running: group.workload.running || container.running };
    group.members.push({ c, container });
    groups.set(key, group);
  }
  return [...groups.values()];
}
