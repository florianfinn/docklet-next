import { CheckCircle2, Clock3, Loader2, Ban, XCircle } from "lucide-react";
import { useEffect, useState } from "react";

import type { ActionRun, ActionStatus, ActionStep, StepState } from "@/domain/model";
import { serverNow } from "@/shared/lib/server-clock";

const TERMINAL = new Set(["succeeded", "partial", "failed", "skipped", "canceled", "needs_attention"]);

/** Keep the observed phase trace intact, separating scheduler settlement from actual work. */
export function runPhase(run: ActionRun) {
  const phases = run.steps.filter((step) => !step.schedulerState || !TERMINAL.has(step.schedulerState));
  const outcome = run.steps.findLast((step) => step.schedulerState && TERMINAL.has(step.schedulerState))?.schedulerState;
  const index = phases.findIndex((step) => step.state === "running" || step.state === "error");
  return { phases, outcome, index, step: phases[index] as ActionStep | undefined };
}

/** How long a settled action toast stays; failures stay longer so the diagnosis can be read. */
export const TOAST_LIFETIME = { succeeded: 8000, failed: 20000, cancelled: 8000 } as const;

/**
 * data-tone of run surfaces. "run" is the brand primary with the secondary
 * colour as edge (notifications.css); success and failure colours appear only
 * once a run has settled.
 */
export const RUN_TONE = { queued: "gray", running: "run", succeeded: "ok", failed: "err", cancelled: "gray" } as const;

export const isActiveRun = (run: Pick<ActionRun, "status">) => run.status === "running" || run.status === "queued";

export const RUN_ICON = { queued: Clock3, running: Loader2, succeeded: CheckCircle2, failed: XCircle, cancelled: Ban } as const;

/** Step colours: brand while the run is running, semantic once it has settled. */
export function stepTone(state: StepState, status: ActionStatus): "run" | "ok" | "err" | "gray" {
  if (state === "error") return "err";
  if (state === "pending" || state === "skipped") return "gray";
  if (state === "running") return "run";
  return status === "running" || status === "queued" ? "run" : "ok";
}

/** Whole seconds since the start, at least 1; settled runs use their end time. */
export function elapsedSeconds(run: Pick<ActionRun, "startedAt" | "finishedAt">, now: number): number {
  const end = run.finishedAt ? new Date(run.finishedAt).getTime() : now;
  return Math.max(1, Math.round((end - new Date(run.startedAt).getTime()) / 1000));
}

/**
 * Refining the hub clock estimate moves it back by at most half an answer's bound (1.5 s). The
 * shown time never goes back unless the estimate itself drops by more than that between two ticks
 * (a skew correction, applied at once); smaller drops are held until the estimate catches up.
 */
const REFINEMENT_MS = 1500;
export type Clock = { estimate: number; shown: number };
export function nextClock(previous: Clock, estimate: number): Clock {
  return { estimate, shown: estimate < previous.estimate - REFINEMENT_MS ? estimate : Math.max(previous.shown, estimate) };
}

/** Hub-clock time for running actions, updated once per second; frozen while nothing runs. */
export function useNow(running: boolean): number {
  const [clock, setClock] = useState<Clock>(() => { const estimate = serverNow(); return { estimate, shown: estimate }; });
  useEffect(() => {
    if (!running) return;
    // Sampled at the tick: React may run the updater later, against a newer clock.
    const id = setInterval(() => { const estimate = serverNow(); setClock((previous) => nextClock(previous, estimate)); }, 1000);
    return () => clearInterval(id);
  }, [running]);
  return clock.shown;
}
