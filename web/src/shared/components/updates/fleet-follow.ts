// Source: docklet-next/issues/682
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original marker for the combined update this browser tab started and follows.

import { useEffect, useSyncExternalStore } from "react";

const KEY = "docklet.fleet-follow";
/** An abandoned marker stops reopening the view; a combined update normally settles well within this. */
export const FOLLOW_TTL = 2 * 60 * 60 * 1000;
export interface FollowedFleet { fleetId: string; principalId: string; at: number }
const listeners = new Set<() => void>();
let memory: string | null = null;

const raw = (): string | null => {
  try { return globalThis.sessionStorage?.getItem(KEY) ?? memory; } catch { return memory; }
};
function parse(value: string | null): FollowedFleet | undefined {
  if (!value) return undefined;
  try {
    const row = JSON.parse(value) as Partial<FollowedFleet>;
    return typeof row.fleetId === "string" && typeof row.principalId === "string" && typeof row.at === "number" ? row as FollowedFleet : undefined;
  } catch { return undefined; }
}

/** Follows one combined update in this tab, for the administrator who started it, across the reload after the hub update. */
export function followFleet(fleet: { fleetId: string; principalId: string } | undefined): void {
  memory = fleet ? JSON.stringify({ ...fleet, at: Date.now() }) : null;
  try {
    if (memory) globalThis.sessionStorage?.setItem(KEY, memory);
    else globalThis.sessionStorage?.removeItem(KEY);
  } catch { /* The in-memory marker still covers this page. */ }
  listeners.forEach((listener) => listener());
}

/** The stored marker while it has not expired; a string keeps the snapshot stable between reads. */
function snapshot(): string | null {
  const value = raw(), row = parse(value);
  return row && Date.now() - row.at < FOLLOW_TTL ? value : null;
}

const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener); }; };

/** The stored, unexpired marker of any principal. */
function useMarker(): FollowedFleet | undefined {
  const row = parse(useSyncExternalStore(subscribe, snapshot, () => null)), at = row?.at;
  // Expiry is a change too: notify readers when the marker ages out, even if nothing else renders.
  useEffect(() => {
    if (at === undefined) return;
    const timer = setTimeout(() => listeners.forEach((listener) => listener()), Math.max(0, at + FOLLOW_TTL - Date.now()) + 1);
    return () => clearTimeout(timer);
  }, [at]);
  return row;
}

/** The followed update for this principal, unless the marker belongs to someone else or has expired. */
export function useFollowedFleet(principalId: string | undefined): FollowedFleet | undefined {
  const row = useMarker();
  return row && principalId && row.principalId === principalId ? row : undefined;
}

/** Whether an unexpired marker exists, before the signed-in principal is known (the reload into the agent progress). */
export function useHasFleetMarker(): boolean {
  return useMarker() !== undefined;
}

/** Whether this tab follows a combined update for this principal; the hub update screen words its hand-off by it. */
export function useFollowsFleet(principalId: string | undefined): boolean {
  return useFollowedFleet(principalId) !== undefined;
}
