// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original settlement lock for stack lifecycle actions.

import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { queryKeys } from "@/data/query-keys";
import { useAdapter } from "@/data/use-adapter";

/** Post-settlement reads requested before the lock waits for any later publication. */
const READ_ATTEMPTS = 3;
const RETRY_MS = 1_000;

type Settlement = { id: string; settling: boolean; after?: number };

/**
 * A stack read taken while a run stops or removes containers can still be
 * published after the run settles (a read joined at settlement, or a refresh
 * owner's last repeat) and flip Start and Stop. After each settled run of the
 * stack, Start, Stop and Restart stay locked until a stack read that started
 * after the settlement has published and no read is in flight. While a run is
 * active, the run gate already joins or refuses lifecycle starts.
 * `blocked()` answers synchronously, so a click in the same task as the
 * settlement notice cannot slip through before the disabled state renders.
 */
export function useStackRunLock(stackId: string): { locked: boolean; blocked: () => boolean } {
  const client = useQueryClient();
  const adapter = useAdapter();
  const fetching = useIsFetching({ queryKey: queryKeys.stack(stackId), exact: true }) > 0;
  const updatedAt = client.getQueryState(queryKeys.stack(stackId))?.dataUpdatedAt ?? 0;
  const [settlement, setSettlement] = useState<Settlement>({ id: stackId, settling: false });
  const pending = useRef<Settlement>(settlement);
  let current = settlement;
  if (current.id !== stackId) current = { id: stackId, settling: false };
  else if (current.settling && current.after !== undefined && updatedAt > current.after && !fetching) current = { id: stackId, settling: false };
  if (current !== settlement) setSettlement(current);

  useEffect(() => {
    pending.current = current;
  });

  useEffect(() => adapter.subscribeStackTerminals?.((target) => {
    if (target.stackId !== stackId) return;
    const next = { id: stackId, settling: true };
    pending.current = next;
    setSettlement(next);
  }), [adapter, stackId]);

  const settling = current.settling;
  const reading = current.after === undefined;
  useEffect(() => {
    if (!settling || !reading) return;
    let live = true;
    const key = queryKeys.stack(stackId);
    void (async () => {
      // Joins whatever read is in flight now; it may have started before the settlement.
      await client.refetchQueries({ queryKey: key, exact: true }, { cancelRefetch: false });
      if (!live) return;
      // Every read started from here on began after the settlement.
      const after = Date.now();
      setSettlement((state) => (state.id === stackId && state.settling ? { ...state, after } : state));
      for (let attempt = 0; attempt < READ_ATTEMPTS && live; attempt++) {
        if (attempt > 0) await new Promise((resolve) => setTimeout(resolve, RETRY_MS));
        if (!live) return;
        await client.refetchQueries({ queryKey: key, exact: true }, { cancelRefetch: false });
        if ((client.getQueryState(key)?.dataUpdatedAt ?? 0) > after) return;
      }
    })();
    return () => { live = false; };
  }, [client, stackId, settling, reading]);

  return { locked: settling, blocked: () => pending.current.id === stackId && pending.current.settling };
}
