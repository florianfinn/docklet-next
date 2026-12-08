// Source: docklet-next/issues/807
// Revision: ce76f788b01dac4b76510afb0e16cdf8cd17509c
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original M55 #807 security workloads of scanned images.

import type { ImageConsumer } from "./images";

/**
 * A user workload of a scanned image: a Docklet stack (all its containers on that host) or any other container.
 * Ids are host-scoped inventory ids; Compose project and service of other containers are display only.
 */
export interface SecurityWorkload {
  kind: "stack" | "container";
  id: string;
  hostId: string;
  name: string;
  project?: string;
  service?: string;
  /** At least one member using this image runs. */
  running: boolean;
}

/** Workloads of one image; system consumers (Docklet's own agent, unattributed usage) never become user links. */
export function imageWorkloads(consumers: readonly ImageConsumer[]): SecurityWorkload[] {
  const out = new Map<string, SecurityWorkload>();
  for (const c of consumers) {
    if (c.system) continue;
    const running = c.state === "running";
    if (c.stackId) {
      const key = `stack:${c.stackId}`;
      const seen = out.get(key);
      if (seen) seen.running ||= running;
      else out.set(key, { kind: "stack", id: c.stackId, hostId: c.hostId, name: c.stackName ?? c.stackId, running });
    } else {
      out.set(`container:${c.containerId}`, { kind: "container", id: c.containerId, hostId: c.hostId, name: c.name, ...(c.project ? { project: c.project } : {}), ...(c.serviceName ? { service: c.serviceName } : {}), running });
    }
  }
  return [...out.values()];
}

/** Label of a workload: Compose project and service for containers outside Docklet stacks, otherwise its name. */
export function workloadLabel(w: SecurityWorkload): string {
  return w.kind === "container" && w.project ? `${w.project} · ${w.service ?? w.name}` : w.name;
}

export const workloadKey = (w: Pick<SecurityWorkload, "kind" | "id">) => `${w.kind}:${w.id}`;

/** App route of a workload: the stack page or the container page. */
export function workloadPath(w: Pick<SecurityWorkload, "kind" | "id">): string {
  return w.kind === "stack" ? `/stacks/${encodeURIComponent(w.id)}` : `/containers/${encodeURIComponent(w.id)}`;
}
