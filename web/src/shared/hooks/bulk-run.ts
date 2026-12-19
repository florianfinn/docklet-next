// Source: docklet-next/issues/349
// Revision: b5068aff3da7eac11f208d1f4d8c9068d4a8c073
// Retrieved: 2026-11-06
// License: Apache-2.0
// Deviations: Original bounded bulk admission and captured result ownership. M19 web consumer integration. M64 #533: unparented containers are skipped as refused.

import type { ImageBinding } from "@/data/http/update-binding";
import type { UpdateInfo } from "@/domain/model";
import { hasUpdate } from "@/domain/updates";
import type { DockletAdapter, RuntimeCommandRequest, StackDeployOptions } from "@/data/adapter";
import { AdapterOutcomeError } from "@/data/capability";
import { identityLifetime } from "@/data/identity-lifetime";
import { isRunBusy } from "@/data/run-gate";

export interface BulkItem { id: string; name: string; host: string; kind: "stack" | "container"; stale?: boolean }
export type BulkAction = "start" | "stop" | "restart" | "redeploy" | "update";
export interface BulkResult extends BulkItem { outcome: "started" | "joined" | "skipped" | "failed"; code?: string; error?: unknown; runId?: string }
export const bulkOperation = (kind: BulkItem["kind"], action: BulkAction) => kind === "container" ? "runContainerCommand" : action === "update" ? "installStackUpdates" : action === "redeploy" ? "redeployStack" : "runStackCommand";

export async function mapFour<T, R>(items: readonly T[], visit: (item: T, index: number) => Promise<R>): Promise<R[]> {
  const values: R[] = new Array(items.length);
  let next = 0;
  await Promise.all(Array.from({ length: Math.min(4, items.length) }, async () => {
    for (;;) { const index = next++; if (index >= items.length) return; values[index] = await visit(items[index]!, index); }
  }));
  return values;
}
export function bulkErrorCode(error: unknown) {
  return isRunBusy(error) ? "run.busy" : error instanceof AdapterOutcomeError ? error.outcome.kind === "not-available" ? error.outcome.reasonCode : error.outcome.code : "http.error";
}
/** Every request owns its copied label and reaches the same adapter admission as a single action. */
export async function runBulk(adapter: DockletAdapter, selection: readonly BulkItem[], action: BulkAction, revisions?: ReadonlyMap<string, string>, deployOptions?: ReadonlyMap<string, StackDeployOptions>): Promise<BulkResult[]> {
  const snapshot = selection.map((item) => ({ ...item }));
  const lifetime = identityLifetime(adapter), version = lifetime.version();
  const ended = () => !lifetime.active() || version !== lifetime.version();
  return mapFour(snapshot, async (item): Promise<BulkResult> => {
    const fail = (code: string, error?: unknown): BulkResult => ({ ...item, outcome: "failed", code, error });
    if (ended()) return fail("session.ended");
    if (item.stale) return { ...item, outcome: "skipped", code: "inventory.stale" };
    try {
      const capability = await adapter.getCapability(bulkOperation(item.kind, action), { kind: item.kind, id: item.id });
      if (ended()) return fail("session.ended");
      if (!capability.available) return { ...item, outcome: "skipped", code: capability.disabledReasonCode };
      const request: RuntimeCommandRequest = { kind: item.kind, id: item.id, command: action, ...(action === "update" ? { input: { expectedRevision: revisions?.get(item.id) ?? "" } } : {}), ...(deployOptions?.has(item.id) ? { deployOptions: deployOptions.get(item.id) } : {}) };
      const result = adapter.admitRuntimeCommand ? await adapter.admitRuntimeCommand(request, { quiet: true }) : { outcome: "started" as const, runId: item.kind === "container" ? await adapter.runContainerCommand(item.id, action as "start" | "stop" | "restart") : action === "update" ? await adapter.installStackUpdates(item.id, request.input) : await adapter.runStackCommand(item.id, action, request.deployOptions) };
      if (ended()) return fail("session.ended");
      return { ...item, ...result };
    } catch (error) {
      const code = ended() ? "session.ended" : bulkErrorCode(error);
      // Bulk start/stop never asks for the unparented-container confirmation; the item is listed as refused.
      return code === "runtime.parent-unresolved" ? { ...item, outcome: "skipped", code, error } : fail(code, error);
    }
  });
}
export interface BulkUpdateItem { item: BulkItem; count: number; manual?: { binding: ImageBinding; update: UpdateInfo }[]; revision?: string; code?: string; error?: unknown }
export async function readBulkUpdates(adapter: DockletAdapter, items: readonly BulkItem[]): Promise<BulkUpdateItem[]> {
  const hosts = adapter.kind === "http" && adapter.getUpdateEligibility ? await adapter.listHosts().catch(() => []) : undefined;
  return mapFour(items.map((item) => ({ ...item })), async (item) => {
    try {
      const capability = await adapter.getCapability("installStackUpdates", { kind: "stack", id: item.id });
      if (!capability.available || item.stale) return { item, count: 0, code: item.stale ? "inventory.stale" : capability.disabledReasonCode };
      if (!adapter.getAutoUpdatePolicy || !adapter.getUpdateBaseline) return { item, count: 0, code: "bulk.not-checked" };
      const hostId = item.id.split("~")[0];
      const supportsEligibility = !hosts || hostId === "0" || (hosts.find(host => host.id === hostId)?.componentVersion?.agentContractVersion ?? 0) >= 23;
      const eligibility = supportsEligibility && adapter.getUpdateEligibility ? await adapter.getUpdateEligibility(item.id) : undefined;
      const stack = eligibility ? await adapter.getStack(item.id) : undefined;
      const manual = eligibility ? (eligibility.project ? [eligibility.project] : eligibility.services.flatMap(row => row.binding ? [row.binding] : [])).flatMap(binding => {
        const update = stack?.services.find(s => s.name === binding.service)?.update;
        return update && hasUpdate(update) ? [{ binding, update }] : [];
      }) : [];
      if (manual.length) return { item, count: manual.length, manual, code: "update.image-binding-unsupported" };
      const policy = await adapter.getAutoUpdatePolicy(item.id);
      if (policy.stale || policy.code) return { item, count: 0, code: policy.code ?? "bulk.not-checked" };
      if (!policy.candidates.length) return { item, count: 0, code: "bulk.up-to-date" };
      const baseline = await adapter.getUpdateBaseline(item.id);
      return baseline.available ? { item, count: policy.candidates.length, revision: baseline.savedRevision } : { item, count: 0, code: baseline.code ?? "bulk.not-checked" };
    } catch (error) { return { item, count: 0, code: bulkErrorCode(error), error }; }
  });
}
