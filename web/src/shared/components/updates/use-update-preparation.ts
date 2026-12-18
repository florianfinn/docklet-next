// Source: docklet-next/issues/871
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 polling of a pending stack update's per-service check states.

import { useEffect, useRef, useState } from "react";
import { useAdapter } from "@/data/use-adapter";
import { identityLifetime } from "@/data/identity-lifetime";
import type { LifecycleInput } from "@/domain/stack-updates";
import type { PreparationRow } from "@/data/http/update-preparation";

export type { PreparationRow };

export const PREPARATION_FIRST_READ_MS = 1_000;
export const PREPARATION_POLL_MS = 1_000;
export const PREPARATION_READ_BUDGET_MS = 2_500;

export interface PreparationWatch {
  /** Ends polling when the start request settles; a refusal reads the record once more. */
  stop(refused: boolean): void;
}

/** Polls the hub's progress record of the stack update attempt the dialog sent.
 * Reads run one at a time; answers of an earlier attempt or viewer are dropped. */
export function useUpdatePreparation() {
  const adapter = useAdapter();
  const [rows, setRows] = useState<PreparationRow[]>();
  const session = useRef(0), cancel = useRef<() => void>(undefined);
  const end = () => { ++session.current; cancel.current?.(); cancel.current = undefined; };
  useEffect(() => end, []);
  function start(stackId: string, input: LifecycleInput): PreparationWatch {
    end();
    setRows(undefined);
    const ticket = session.current, life = identityLifetime(adapter), viewer = life.version();
    const owns = () => ticket === session.current && viewer === life.version() && life.active();
    let stopped = false, timer: ReturnType<typeof setTimeout> | undefined, inflight: Promise<void> = Promise.resolve();
    const controllers = new Set<AbortController>();
    const read = () => {
      inflight = inflight.then(async () => {
        if (!owns() || !adapter.readUpdatePreparation) return;
        const controller = new AbortController(), budget = setTimeout(() => controller.abort(), PREPARATION_READ_BUDGET_MS);
        controllers.add(controller);
        try {
          const result = await adapter.readUpdatePreparation(stackId, input, controller.signal);
          if (owns() && result?.preparation.available && result.preparation.services.length > 0) setRows(result.preparation.services);
        } catch { /* An absent or failed read keeps the fallback text. */ }
        finally { clearTimeout(budget); controllers.delete(controller); }
      });
      return inflight;
    };
    const poll = () => { timer = undefined; void read().then(() => { if (!stopped && owns()) timer = setTimeout(poll, PREPARATION_POLL_MS); }); };
    timer = setTimeout(poll, PREPARATION_FIRST_READ_MS);
    cancel.current = () => { stopped = true; if (timer) clearTimeout(timer); for (const controller of controllers) controller.abort(); };
    return {
      stop(refused) {
        if (!owns()) return;
        stopped = true;
        if (timer) clearTimeout(timer);
        timer = undefined;
        if (refused) void read();
      },
    };
  }
  const reset = () => { end(); setRows(undefined); };
  return { rows, start, reset };
}
