// Source: docklet-next/issues/859
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 activity topic colours.

import type { ActionKind, ActionRun, EventKind } from "@/domain/model";

export const TOPIC_COLOR = {
  operations: "var(--primary-text)",
  updates: "var(--cyan)",
  checks: "var(--info)",
  maintenance: "var(--muted-foreground)",
} as const;

type Topic = keyof typeof TOPIC_COLOR;

const RUN_TOPIC = {
  activity: "operations", deploy: "operations", redeploy: "operations", start: "operations",
  stop: "operations", restart: "operations", recreate: "operations", "auto-heal": "operations",
  "load-alert": "operations", update: "updates", pull: "updates",
  "check-updates": "checks", scan: "checks", "repository-check": "checks",
  prune: "maintenance", restore: "maintenance", backup: "maintenance", "volume-restore": "maintenance",
  reconnect: "maintenance", onboard: "maintenance", "agent-restart": "maintenance",
} satisfies Record<ActionKind, Topic>;

const EVENT_TOPIC = {
  activity: "operations", deploy: "operations", restart: "operations", update: "updates",
  health: "checks", scan: "checks", host: "maintenance", backup: "maintenance", config: "maintenance",
} satisfies Record<EventKind, Topic>;

export const FLEET_UPGRADE = "system.update-all";
export const isFleetUpgradeChild = (operation: string | undefined) => operation === "agent.update" || operation === "hub.update";

export function runTopicColor(kind: string, operation?: ActionRun["sourceOperation"]) {
  const topic = operation === FLEET_UPGRADE || isFleetUpgradeChild(operation) ? "updates"
    : Object.hasOwn(RUN_TOPIC, kind) ? RUN_TOPIC[kind as ActionKind] : "operations";
  return TOPIC_COLOR[topic];
}

export function eventTopicColor(kind: string) {
  return TOPIC_COLOR[Object.hasOwn(EVENT_TOPIC, kind) ? EVENT_TOPIC[kind as EventKind] : "operations"];
}
