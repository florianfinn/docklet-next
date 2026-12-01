// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original run-aware lock for stack lifecycle actions.

import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { queryKeys } from "@/data/query-keys";
import { useActionRuns } from "@/data/live";
import type { ActionStatus } from "@/domain/model";

const ACTIVE: ReadonlySet<ActionStatus> = new Set<ActionStatus>(["queued", "running"]);

type Watch = { id: string; active: boolean; settling: boolean; read: boolean };

/**
 * Over HTTP a stack carries no busy marker, and reads taken while a run stops or
 * removes containers can flip Start and Stop. Lifecycle actions stay locked
 * while a run of the stack is active and after it settles, until a stack read
 * requested after the settlement has answered and no further read is in flight.
 */
export function useStackRunLock(stack: { id: string; busyActionId?: string }): boolean {
  const client = useQueryClient();
  const active = useActionRuns().some((run) => run.stackId === stack.id && ACTIVE.has(run.status));
  const fetching = useIsFetching({ queryKey: queryKeys.stack(stack.id), exact: true }) > 0;
  const [watch, setWatch] = useState<Watch>({ id: stack.id, active, settling: false, read: false });
  let next = watch;
  if (watch.id !== stack.id) next = { id: stack.id, active, settling: false, read: false };
  else if (watch.active !== active) next = { ...watch, active, settling: !active, read: false };
  else if (watch.settling && watch.read && !fetching) next = { ...watch, settling: false };
  if (next !== watch) setWatch(next);
  const { id, settling } = next;
  useEffect(() => {
    if (!settling) return;
    let live = true;
    // Joins a read already in flight; a refresh owner repeats it if the settlement superseded it.
    void client.invalidateQueries({ queryKey: queryKeys.stack(id), exact: true }, { cancelRefetch: false }).finally(() => {
      if (live) setWatch((current) => (current.id === id && current.settling ? { ...current, read: true } : current));
    });
    return () => { live = false; };
  }, [client, id, settling]);
  return !!stack.busyActionId || active || settling;
}
