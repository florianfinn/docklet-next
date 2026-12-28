// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original console report for failed background work.

import { AdapterOutcomeError } from "@/data/capability";

const reported = new Set<string>();

/** Background work has no caller that could show its failure: name each kind once in the console. */
export function reportAdapterError(error: unknown): void {
  const kind = error instanceof AdapterOutcomeError && error.outcome.kind === "error" ? error.outcome.code : String(error);
  if (reported.has(kind)) return;
  reported.add(kind);
  console.warn("docklet:adapter-error", kind);
}
