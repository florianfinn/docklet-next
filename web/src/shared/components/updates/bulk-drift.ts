// Source: docklet-next/issues/820
// Revision: e65957900298136facdfc560c059b131bb523644
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original bulk start/redeploy consent for drifted stacks. M64 #533: a cancelled drift-unavailable consent skips with its code.

import type { DockletAdapter } from "@/data/adapter";
import { identityLifetime } from "@/data/identity-lifetime";
import type { Stack } from "@/domain/model";
import { runBulk, type BulkItem, type BulkResult } from "@/shared/hooks/bulk-run";
import { requestImageDriftConfirmation } from "./image-drift-request";

/** Confirms drifted stacks one after the other; each confirmed stack is admitted at once with its consent, a
 * cancelled one is reported as skipped. Resolves with every stack's result for one bulk summary, or undefined when
 * the identity that started the action ended meanwhile (its results never reach the next identity). */
export function confirmDriftedBulk(adapter: DockletAdapter, action: "start" | "redeploy", drifted: readonly Stack[], items: readonly BulkItem[]): Promise<BulkResult[] | undefined> {
  const lifetime = identityLifetime(adapter), version = lifetime.version();
  return Promise.all(drifted.map((stack) => new Promise<BulkResult[]>((resolve) => {
    const item = items.find((entry) => entry.id === stack.id)!;
    requestImageDriftConfirmation({
      stack, command: action,
      onAccepted: (options) => { const started = runBulk(adapter, [item], action, undefined, new Map([[stack.id, options]])); resolve(started); return started; },
      onCancelled: () => resolve([{ ...item, outcome: "skipped", code: stack.driftUnavailable ? "compose.drift-unavailable" : "compose.image-drift" }]),
    });
  }))).then((results) => (lifetime.active() && lifetime.version() === version ? results.flat() : undefined));
}
