// Source: docklet-next/issues/743
// Revision: 415aab944aab16ebb25aac1abc6572c2c181720c
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original settlement fence for stack lifecycle actions.

import { useQueryClient, type QueryClient } from "@tanstack/react-query";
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

/**
 * Settlement fences per stack, owned outside the header so a remount or a
 * later route visit sees them. A terminal notice starts a new generation and
 * fences the stack. Only a non-manual successful publication of a stack fetch
 * that started in the current generation releases it: a fetch that started
 * before the settlement (joined at the notice, or published by a refresh
 * owner's last repeat) cannot, nor can an optimistic cache write.
 */
class SettlementFences {
  private readonly fences = new Map<string, Fence>();
  private readonly listeners = new Set<() => void>();
  private readonly client: QueryClient;

  constructor(client: QueryClient, adapter: DockletAdapter) {
    this.client = client;
    adapter.subscribeStackTerminals?.(({ stackId }) => this.settle(stackId));
    client.getQueryCache().subscribe((event) => {
      const [root, stackId] = event.query.queryKey as unknown[];
      if (root !== "stack" || typeof stackId !== "string") return;
      if (event.type === "removed") { if (this.fences.delete(stackId)) this.emit(); return; }
      if (event.type !== "updated") return;
      const fence = this.fences.get(stackId);
      if (!fence) return;
      const action = event.action;
      if (action.type === "fetch") { fence.fetchGeneration = fence.generation; return; }
      // A reset (identity change) leaves no data: the next user's first read starts unfenced.
      if (action.type === "setState" && event.query.state.data === undefined) { this.fences.delete(stackId); this.emit(); return; }
      if (!fence.fenced) return;
      const current = fence.fetchGeneration === fence.generation;
      if (action.type === "success" && !action.manual) {
        if (current) { fence.fenced = false; this.emit(); } else this.read(stackId);
      } else if (action.type === "error") {
        if (!current) this.read(stackId);
        else if (fence.retries++ < READ_RETRIES) { const generation = fence.generation; setTimeout(() => this.read(stackId, generation), RETRY_MS); }
      } else if (action.type === "setState" && event.query.state.fetchStatus === "idle") {
        // A cancelled read (an optimistic write cancels the stack query) reverts without publishing.
        this.read(stackId);
      }
    });
  }

  fenced(stackId: string): boolean { return this.fences.get(stackId)?.fenced ?? false; }

  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };

  private settle(stackId: string) {
    const previous = this.fences.get(stackId);
    const fence: Fence = { generation: (previous?.generation ?? 0) + 1, fenced: true, fetchGeneration: previous?.fetchGeneration ?? 0, retries: 0 };
    this.fences.set(stackId, fence);
    this.emit();
    if (this.client.getQueryState(queryKeys.stack(stackId))?.fetchStatus !== "fetching") this.read(stackId);
  }

  /** Requests a stack read unless one is in flight; its completion is handled by the cache events above. */
  private read(stackId: string, generation?: number) {
    const fence = this.fences.get(stackId);
    if (!fence?.fenced || (generation !== undefined && fence.generation !== generation) || this.client.getQueryState(queryKeys.stack(stackId))?.fetchStatus === "fetching") return;
    void this.client.refetchQueries({ queryKey: queryKeys.stack(stackId), exact: true }, { cancelRefetch: false });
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
 * Start, Stop and Restart of a stack are locked while one of its runs is
 * observed active and, after each settled run, until a stack read that started
 * after the settlement has published. `blocked()` answers synchronously at
 * click time, so a click in the task of a settlement notice cannot slip
 * through before the disabled state renders.
 */
export function useStackRunLock(stackId: string): { locked: boolean; blocked: () => boolean } {
  const client = useQueryClient();
  const adapter = useAdapter();
  const fences = fencesFor(client, adapter);
  const fenced = useSyncExternalStore(fences.subscribe, () => fences.fenced(stackId), () => fences.fenced(stackId));
  const active = useActionRuns().find((run) => run.stackId === stackId && ACTIVE.has(run.status));
  const runId = active?.id, hostId = active?.hostId;
  useEffect(() => {
    if (!runId || !hostId || !adapter.confirmRun) return;
    const timer = setInterval(() => { void adapter.confirmRun!(hostId, runId).catch(() => undefined); }, CONFIRM_MS);
    return () => clearInterval(timer);
  }, [adapter, runId, hostId]);
  const locked = fenced || !!active;
  return { locked, blocked: () => fences.fenced(stackId) || !!active };
}
