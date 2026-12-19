// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original shared drift confirmation request shape. M64 #533: drift-unavailable consent.
import type {Stack} from "@/domain/model";
import type {StackCommand,StackDeployOptions} from "@/data/adapter";
export const driftServices = (stack: Pick<Stack,"services">) => stack.services.filter(service => service.update.runningImageRefs?.length).filter((service,index,rows) => rows.findIndex(row => row.name===service.name)===index);
// A deploy-type command first asks for consent when drift rows are shown or the drift check could not be read (#533).
export const needsDriftConfirmation = (stack: Pick<Stack,"services"|"driftUnavailable">) => driftServices(stack).length>0 || !!stack.driftUnavailable;
// Consent already carried by the options; a confirmed request is sent as is.
export const driftConsented = (options?: StackDeployOptions) => !!options?.imageDriftAccepted || !!options?.driftUnavailableAccepted;
export interface ImageDriftRequest { stack: Stack; command: StackCommand; options?: StackDeployOptions; remedyOnly?: boolean; onAccepted?: (options: StackDeployOptions) => unknown; onCancelled?: () => void }
// The last deploy-type request sent per stack; a refused run is confirmed with exactly this command and these options.
const sentRequests = new Map<string, { command: StackCommand; options?: StackDeployOptions }>();
export function rememberStackRequest(stackId: string, command: StackCommand, options?: StackDeployOptions) { sentRequests.set(stackId, { command, options }); }
export function clearSentStackRequests(stackId?: string) { if (stackId) sentRequests.delete(stackId); else sentRequests.clear(); }
export function sentStackRequest(stackId: string) { return sentRequests.get(stackId); }
export function requestImageDriftConfirmation(request: ImageDriftRequest) { window.dispatchEvent(new CustomEvent("docklet:image-drift",{detail:request})); }
// A bulk start or redeploy sends drifted stacks through their confirmation, one after the other; the rest run as a batch.
export function partitionDriftedDeploy<T extends { id: string }>(action: string, items: readonly T[], stacks: readonly Stack[]): { run: T[]; drifted: Stack[] } {
 const run: T[] = [], drifted: Stack[] = [];
 if (action !== "start" && action !== "redeploy") return { run: [...items], drifted };
 for (const item of items) { const stack = stacks.find(row => row.id === item.id); if (stack && needsDriftConfirmation(stack)) drifted.push(stack); else run.push(item); }
 return { run, drifted };
}

// Retain the requested deploy mode when a newly discovered drift refuses admission.
// Unobserved receipts expire and the bounded map also limits memory during a disconnected feed.
class DriftIntents extends Map<string, ImageDriftRequest> {
 override set(id: string, request: ImageDriftRequest) {
  super.delete(id);
  super.set(id, request);
  if (this.size > 128) this.delete(this.keys().next().value!);
  return this;
 }
}
export const imageDriftIntents = new DriftIntents();
const intentDeadlines = new WeakMap<ImageDriftRequest, number>();
export function rememberImageDriftIntent(id: string, request: ImageDriftRequest) {
 intentDeadlines.set(request, Date.now() + 300_000);
 imageDriftIntents.set(id, request);
}
export function pruneImageDriftIntents(observed: ReadonlyMap<string, string> = new Map()) {
 for (const [id, request] of imageDriftIntents) if (!observed.has(id) && (intentDeadlines.get(request) ?? 0) <= Date.now()) imageDriftIntents.delete(id);
}
