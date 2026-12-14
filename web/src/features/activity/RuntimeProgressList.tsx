// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-20
// License: Apache-2.0
// Deviations: Original guarded command and notification consumer for issues #126 and #110.

import type { ActionStatus } from "@/domain/model";
import { ProgressList } from "@/shared/component-set/progress-list";
import { StepTrack } from "./ActionSteps";
import { RUN_TONE } from "./run-phase";

const METER_STYLE = "[&_[data-slot=item]]:gap-0 [&_[data-slot=item]]:border-0 [&_[data-slot=item]]:p-0 [&_[data-slot=item]]:bg-transparent [&_[data-slot=item-content]]:sr-only";

/** An empty plan has no meter. Unknown totals use the same travelling segment as step tracks. */
export function RuntimeProgressList({ id, label, progress, status }: { id: string; label: string; progress: number | null | undefined; status: ActionStatus }) {
  if (progress === undefined) return null;
  if (progress === null) return <div role="progressbar" aria-label={label} className="my-1.5 pl-7">
    <StepTrack steps={[]} status="running" thin travelling />
  </div>;
  return <ProgressList
    className={`pl-7 ${METER_STYLE}`}
    items={[{ id: `${id}-progress`, title: label, description: null, tone: status === "running" ? "accent" : RUN_TONE[status], progress }]}
  />;
}
