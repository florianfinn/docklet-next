// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-20
// License: Apache-2.0
// Deviations: Original guarded command and notification consumer for issues #126 and #110.

import type { components } from "@/api/generated/schema";
import type { ActionRun } from "@/domain/model";

/** Consumer-only detail evidence; no additional activity or wire field is required. */
export interface RuntimePresentation {
  healthWaitSkippable?: boolean;
  healthWaitSkipped?: { starting: string[]; notRunningOrCompleted: string[]; awaitingVerification: string[] };
  unknownReason?: string;
  resultCode?: string;
  released?: boolean;
  releaseReason?: string;
  lateResult?: string;
  permissionsUnavailable?: boolean;
  canCancel?: boolean;
  canRelease?: boolean;
  currentIntent?: boolean;
  /** False for a targeted publication before any aggregate source observation. */
  sourceObserved?: boolean;
}
export type RuntimeView<T> = T & { runtime?: RuntimePresentation };
export const runtimePresentation = (run: ActionRun): RuntimePresentation | undefined => (run as RuntimeView<ActionRun>).runtime;

export function runtimeState(run: ActionRun): "unconfirmed" | "unverified" | "unknown" | "released" | "interrupted" | "cancelling" | "busy" | "cancellingConflict" | undefined {
  const evidence = runtimePresentation(run);
  if (evidence?.released) return "released";
  if (evidence?.resultCode === "run.busy") return "busy";
  if (evidence?.resultCode === "run.cancelling" && run.status === "failed") return "cancellingConflict";
  if (run.outcomeState === "unknown") {
    if (run.status !== "running" && run.status !== "queued") return "unverified";
    return evidence?.unknownReason ? "unknown" : "unconfirmed";
  }
  if (evidence?.resultCode === "runtime.interrupted") return "interrupted";
  if (run.cancelRequested && (run.status === "queued" || run.status === "running")) return "cancelling";
  return undefined;
}


type Reason = NonNullable<components["schemas"]["ActivityRuntimeHealthSkip"]["reason"]>;
/** One exhaustive mapping for the control's typed refusal contract. */
export const HEALTH_SKIP_REFUSALS = {
  "not-waiting": "notWaiting", finished: "finished", cancelled: "cancelled",
  "already-requested": "alreadyRequested", "unsupported-run": "unsupportedRun", "unsupported-agent": "unsupportedAgent",
} as const satisfies Record<Reason, string>;
