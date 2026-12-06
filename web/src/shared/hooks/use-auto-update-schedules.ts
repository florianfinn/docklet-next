// Source: docklet-next/docs/design/updates-ui.md
// Revision: 9f4a95fb1bd9eab7ebd7e751841530406f87ab70
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original per-host read of scheduled stack auto-update policies for the stack overview badge and the dashboard Update radar.

import { useQueries } from "@tanstack/react-query";
import { useMemo } from "react";

import { inventoryId } from "@/data/http/inventory-mapping";
import { useAdapter } from "@/data/use-adapter";
import type { Host, Stack } from "@/domain/model";
import type { Schedule } from "@/domain/schedule";
import { windowSchedule } from "@/domain/stack-updates";

/**
 * Scheduled auto-update windows by stack id. The hub keeps stack policies apart
 * from the inventory, so each online host has one policy list query; without
 * the grant a host contributes none. A failed read shows no badges rather than
 * retained ones, and a policy whose target is gone never counts. The demo keeps
 * the policy on the stack. Policy saves refresh it through the "stacks" topic.
 */
export function useAutoUpdateSchedules(stacks: Stack[], hosts: Host[]): Map<string, Schedule> {
  const adapter = useAdapter();
  const live = !!adapter.listUpdatePolicies;
  const online = live ? hosts.filter((h) => h.status === "online") : [];
  const queries = useQueries({
    queries: online.map((host) => ({
      queryKey: ["stack", "auto-update-schedules", host.id],
      queryFn: async () => ((await adapter.getCapability("listUpdatePolicies", { kind: "host", id: host.id })).available ? adapter.listUpdatePolicies!(host.id) : []),
    })),
  });
  // Recompute when a host's list changes, not on every new results array.
  const stamp = `${online.map((h) => h.id).join()}|${queries.map((q) => `${q.dataUpdatedAt}:${q.isError}`).join()}`;
  return useMemo(() => {
    const out = new Map<string, Schedule>();
    if (!live) {
      for (const s of stacks) if (s.autoUpdate.mode === "scheduled") out.set(s.id, s.autoUpdate.schedule);
      return out;
    }
    queries.forEach((q, i) => {
      if (q.isError) return;
      for (const p of q.data ?? []) {
        if (p.targetKind !== "stack" || p.mode !== "scheduled" || !p.window || p.targetMissing) continue;
        out.set(inventoryId(online[i]!.id, p.targetId), windowSchedule(p.window));
      }
    });
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps -- `stamp` stands for the query results and hosts.
  }, [live, stacks, stamp]);
}
