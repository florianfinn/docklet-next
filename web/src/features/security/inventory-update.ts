// Source: docklet-next/issues/812
// Revision: 3141b24b01cae3b0ca23ea0a12e9f2d32163f353
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original #812 single inventory source for workload update state and texts.

import type { ContainerInfo, Stack } from "@/domain/model";
import type { SecurityWorkload } from "@/domain/security-workloads";
import { hasUpdate, summarizeUpdates, updateVisual } from "@/domain/updates";

/** Update state of a workload as the inventory reports it; the update actions and every status text read this one source. */
export function inventoryUpdate(w: SecurityWorkload, stacks: readonly Stack[], containers: readonly ContainerInfo[]) {
  const stack = w.kind === "stack" ? stacks.find((s) => s.id === w.id) : undefined;
  const container = w.kind === "container" ? containers.find((c) => c.id === w.id) : undefined;
  const inventory = stack ?? container;
  const stale = !inventory || !!inventory.inventory?.stale;
  const known = !stale && (stack ? stack.services.some((s) => hasUpdate(s.update)) : !!container && hasUpdate(container.update));
  const visual = stale ? "unknown" : stack ? summarizeUpdates(stack.services).visual : container ? (container.update.incomplete && container.update.state === "current" ? "unknown" : updateVisual(container.update)) : "unknown";
  return { stack, stale, known, state: known ? "available" as const : visual === "current" ? "current" as const : "unknown" as const };
}
export const UPDATE_TEXT_KEYS = { available: "updateAvailable", current: "updateCurrent", unknown: "updateUnknown" } as const;
