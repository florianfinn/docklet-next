// Source: docklet-next/issues/859
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 fleet upgrade grouping.

import type { ActionRun } from "@/domain/model";
import { FLEET_UPGRADE, isFleetUpgradeChild } from "./activity-topic";
import { isActiveRun } from "./run-phase";

export interface RunGroup {
  run: ActionRun;
  children: ActionRun[];
}

export function groupActivityRuns(runs: readonly ActionRun[]): RunGroup[] {
  const parents = new Map(runs.filter((run) => run.sourceOperation === FLEET_UPGRADE).map((run) => [run.id, [] as ActionRun[]]));
  const top: RunGroup[] = [];
  for (const run of runs) {
    const parent = isFleetUpgradeChild(run.sourceOperation) && run.batchId ? parents.get(run.batchId) : undefined;
    if (parent) parent.push(run);
    else top.push({ run, children: parents.get(run.id) ?? [] });
  }
  for (const group of top) group.children.sort((a, b) => Number(isActiveRun(b)) - Number(isActiveRun(a)));
  const active = (group: RunGroup) => isActiveRun(group.run) || group.children.some(isActiveRun);
  return top.sort((a, b) => Number(active(b)) - Number(active(a)));
}
