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
 * Refining the hub clock estimate moves it by at most half an answer's bound (1.5 s), so a running
 * timer holds its value instead of stepping back by that much; a larger move corrects a skewed
 * clock and applies at once.
 */
const REFINEMENT_MS = 1500;
function holdRefinement(previous: number, next: number) {
  return next < previous && previous - next <= REFINEMENT_MS ? previous : next;
}

/** Hub-clock time for running actions, updated once per second; frozen while nothing runs. */
export function useNow(running: boolean): number {
  const [now, setNow] = useState(serverNow);
  useEffect(() => {
    if (!running) return;
    const id = setInterval(() => setNow((previous) => holdRefinement(previous, serverNow())), 1000);
    return () => clearInterval(id);
  }, [running]);
  return now;
}
