// Source: docklet-next/issues/682
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original marker for the combined update this browser tab started and follows.

import { useSyncExternalStore } from "react";

const KEY = "docklet.fleet-follow";
const listeners = new Set<() => void>();
let memory: string | undefined;

const read = (): string | undefined => {
  try { return globalThis.sessionStorage?.getItem(KEY) ?? memory; } catch { return memory; }
};

/** Follows one combined update in this tab across the reload after the hub update. */
export function followFleet(fleetId: string | undefined): void {
  memory = fleetId;
  try {
    if (fleetId) globalThis.sessionStorage?.setItem(KEY, fleetId);
    else globalThis.sessionStorage?.removeItem(KEY);
  } catch { /* The in-memory marker still covers this page. */ }
  listeners.forEach((listener) => listener());
}

export function useFollowedFleet(): string | undefined {
  return useSyncExternalStore((listener) => { listeners.add(listener); return () => listeners.delete(listener); }, read, () => undefined);
}
