// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original settlement fence for stack lifecycle actions; #754 item 1 adds the stack list source for menus.

import { useQueryClient, type QueryCacheNotifyEvent, type QueryClient } from "@tanstack/react-query";
import { useEffect, useSyncExternalStore } from "react";
import type { DockletAdapter } from "@/data/adapter";
import { useActionRuns } from "@/data/live";
import { queryKeys } from "@/data/query-keys";
import { useAdapter } from "@/data/use-adapter";
import type { ActionStatus } from "@/domain/model";

const ACTIVE: ReadonlySet<ActionStatus> = new Set<ActionStatus>(["queued", "running"]);
/** Failed post-settlement reads retried before the fence waits for any later qualifying read. */
const READ_RETRIES = 3;
const RETRY_MS = 1_000;
/** An observed active run is re-confirmed at this interval, so a lost observation cannot pin the lock. */
const CONFIRM_MS = 30_000;

type Fence = { generation: number; fenced: boolean; fetchGeneration: number; retries: number };

/** The read a consumer derives Start/Stop from: the stack detail (page actions) or the stack list (overview and Dashboard menus). */
export type StackSource = "stack" | "stacks";
const sourceKey = (source: StackSource, stackId: string) => source === "stack" ? queryKeys.stack(stackId) : queryKeys.stacks;

/**
 * Settlement fences per source and stack, owned outside the consumers so a
 * remount or a later route visit sees them. A terminal notice starts a new
 * generation and fences the stack for every source. Only a non-manual
 * successful publication of a fetch of that source's exact query that started
 * in the current generation releases it: a fetch that started before the
 * settlement (joined at the notice, or published by a refresh owner's last
 * repeat) cannot, nor can an optimistic cache write or a sub-query such as
 * ["stack", id, "update-policy"].
 */
class SettlementFences {
  private readonly fences: Record<StackSource, Map<string, Fence>> = { stack: new Map(), stacks: new Map() };
  private readonly listeners = new Set<() => void>();
  private readonly client: QueryClient;

  constructor(client: QueryClient, adapter: DockletAdapter) {
    this.client = client;
    adapter.subscribeStackTerminals?.(({ stackId }) => { this.settle("stack", stackId); this.settle("stacks", stackId); });
    client.getQueryCache().subscribe((event) => {
      const key = event.query.queryKey as unknown[];
      if (key.length === 2 && key[0] === "stack" && typeof key[1] === "string") this.update("stack", event, [key[1]]);
      else if (key.length === 1 && key[0] === "stacks") this.update("stacks", event, [...this.fences.stacks.keys()]);
    });
  }

  fenced(source: StackSource, stackId: string): boolean { return this.fences[source].get(stackId)?.fenced ?? false; }

  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };

  private update(source: StackSource, event: QueryCacheNotifyEvent, stackIds: string[]) {
    const fences = this.fences[source];
    const retire = () => { if (stackIds.map((id) => fences.delete(id)).includes(true)) this.emit(); };
    if (event.type === "removed") return retire();
    // A query shown again may hold a fresh-looking publication of a read that started before the settlement (published
    // while unshown), so mounting starts no read: request one for every fence of this source still waiting.
    if (event.type === "observerAdded") { stackIds.forEach((stackId) => this.read(source, stackId)); return; }
    if (event.type !== "updated") return;
    const action = event.action;
    // A reset (identity change) leaves no data: the next user's first read starts unfenced.
    if (action.type === "setState" && event.query.state.data === undefined) return retire();
    // Generations are compared before any read starts: a read requested below dispatches its own fetch event re-entrantly.
    const open = stackIds.flatMap((stackId) => { const fence = fences.get(stackId); return fence ? [{ stackId, fence, current: fence.fetchGeneration === fence.generation }] : []; });
    let released = false;
    for (const { stackId, fence, current } of open) {
      if (action.type === "fetch") { fence.fetchGeneration = fence.generation; continue; }
      if (!fence.fenced) continue;
      if (action.type === "success" && !action.manual) {
        if (current) { fence.fenced = false; released = true; } else this.read(source, stackId);
      } else if (action.type === "error") {
        if (!current) this.read(source, stackId);
        else if (fence.retries++ < READ_RETRIES) { const generation = fence.generation; setTimeout(() => this.read(source, stackId, generation), RETRY_MS); }
      } else if (action.type === "setState" && event.query.state.fetchStatus === "idle") {
        // A cancelled read (an optimistic write cancels the stack query) reverts without publishing.
        this.read(source, stackId);
      }
    }
    if (released) this.emit();
  }

  private settle(source: StackSource, stackId: string) {
    const fences = this.fences[source];
    const previous = fences.get(stackId);
    const fence: Fence = { generation: (previous?.generation ?? 0) + 1, fenced: true, fetchGeneration: previous?.fetchGeneration ?? 0, retries: 0 };
    fences.set(stackId, fence);
    this.emit();
    if (this.client.getQueryState(sourceKey(source, stackId))?.fetchStatus !== "fetching") this.read(source, stackId);
  }

  /**
   * Requests a read unless one is in flight; its completion is handled by the cache events above. Only a shown query
   * is read: an unshown one was invalidated by the terminal refresh and reads on its next mount, and a page left
   * before a delayed terminal is not read again.
   */
  private read(source: StackSource, stackId: string, generation?: number) {
    const fence = this.fences[source].get(stackId);
    const queryKey = sourceKey(source, stackId);
    if (!fence?.fenced || (generation !== undefined && fence.generation !== generation) || this.client.getQueryState(queryKey)?.fetchStatus === "fetching") return;
    void this.client.refetchQueries({ queryKey, exact: true, type: "active" }, { cancelRefetch: false });
  }

  private emit() { this.listeners.forEach((listener) => listener()); }
}

const owners = new WeakMap<QueryClient, WeakMap<DockletAdapter, SettlementFences>>();
function fencesFor(client: QueryClient, adapter: DockletAdapter): SettlementFences {
  let byAdapter = owners.get(client);
  if (!byAdapter) owners.set(client, byAdapter = new WeakMap());
  let fences = byAdapter.get(adapter);
  if (!fences) byAdapter.set(adapter, fences = new SettlementFences(client, adapter));
  return fences;
}

/**
 * Installs this client's and adapter's settlement fences. The app shell calls it, so a terminal notice that arrives
 * before the first lifecycle consumer mounts (bulk Stop, a run from another session, a lazily opened menu) is not missed.
 */
export function useStackSettlementFences(): void {
  fencesFor(useQueryClient(), useAdapter());
}

/**
 * Start, Stop and Restart of a stack are locked while one of its runs is
 * observed active and, after each settled run, until a read of `source` that
 * started after the settlement has published. `blocked()` answers synchronously at
 * click time, so a click in the task of a settlement notice cannot slip
 * through before the disabled state renders.
 */
export function useStackRunLock(stackId: string, source: StackSource = "stack"): { locked: boolean; blocked: () => boolean } {
  const client = useQueryClient();
  const adapter = useAdapter();
  const fences = fencesFor(client, adapter);
  const fenced = useSyncExternalStore(fences.subscribe, () => fences.fenced(source, stackId), () => fences.fenced(source, stackId));
  const active = useActionRuns().find((run) => run.stackId === stackId && ACTIVE.has(run.status));
  const runId = active?.id, hostId = active?.hostId;
  useEffect(() => {
    if (!runId || !hostId || !adapter.confirmRun) return;
    const timer = setInterval(() => { void adapter.confirmRun!(hostId, runId).catch(() => undefined); }, CONFIRM_MS);
    return () => clearInterval(timer);
  }, [adapter, runId, hostId]);
  const locked = fenced || !!active;
  return { locked, blocked: () => fences.fenced(source, stackId) || !!active };
}
