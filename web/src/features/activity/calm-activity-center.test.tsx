// Source: docklet-next/issues/859
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 action center regression coverage.

import { act, cleanup, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { activity, type Activity } from "@/data/http/activity-reader.test-support";
import { mapActivitySummary } from "@/data/http/map-dto";
import { renderRun, type CodedActionRun } from "@/data/message-code";
import type { BulkCheckCounts } from "@/domain/model";
import { renderWithApp } from "@/test/render";
import { ActivityCenter } from "./ActivityCenter";
import { groupActivityRuns } from "./activity-groups";
import { openActivity, activityStore } from "./activity-store";
import { eventTopicColor, runTopicColor } from "./activity-topic";
import { bulkCheckProgress, formatBulkCheckCounts } from "./bulk-check-counts";

const mapped = (id: string, type: string, patch: Partial<Activity> = {}) => mapActivitySummary({
  ...activity(type === "agent.update" ? "edge" : "0", id), resourceType: "system", type, status: "success", ...patch,
});
const parent = () => mapped("fleet", "system.update-all");
const child = () => mapped("agent", "agent.update", { batchId: "fleet" });
const hub = () => mapped("hub", "hub.update", { batchId: "fleet", status: "running", progress: 20 });
const unrelated = () => mapped("job", "job_run", { resourceType: "job", resourceId: "update-check", batchId: "fleet" });
const orphan = () => mapped("orphan", "agent.update", { batchId: "missing-parent" });
const schedulerParent = () => mapped("scheduler", "job_run", { resourceType: "job", resourceId: "update-check" });
const schedulerChild = () => mapped("other-agent", "agent.update", { batchId: "scheduler" });
const renderRuns = (runs: readonly CodedActionRun[]) => runs.map((run) => renderRun(run, "en-US"));

afterEach(() => { cleanup(); activityStore.reset(); setAppLocale("de"); });

it("B2.3 groups fleet children in either order and preserves orphan and scheduler-correlated rows", () => {
  const others = [unrelated(), orphan(), schedulerParent(), schedulerChild()];
  for (const ordered of [[parent(), child(), hub()], [child(), hub(), parent()]]) {
    const grouped = groupActivityRuns(renderRuns([...others, ...ordered]));
    expect(grouped.map(({ run, children }) => [run.id, children.map((item) => item.id)])).toEqual([
      ["fleet", ["hub", "agent"]], ["job", []], ["orphan", []], ["scheduler", []], ["other-agent", []],
    ]);
  }
});

it("B4.2 / B2.3 expands the listed parent when a focused child arrives before it and shows the active child progress", async () => {
  const scroll = vi.spyOn(HTMLElement.prototype, "scrollIntoView");
  const adapter = createDemoAdapter();
  const holder: { push?: (runs: CodedActionRun[]) => void } = {};
  adapter.listActions = async () => [child()];
  adapter.subscribeActions = (push) => { holder.push = push; push([child()]); return () => {}; };
  openActivity("agent");
  renderWithApp(<ActivityCenter />, adapter);
  await waitFor(() => expect(document.getElementById("run-agent") !== null).toBe(true));
  act(() => holder.push!([child(), hub(), parent()]));
  await waitFor(() => {
    const fleet = document.querySelector('[data-run="fleet"]');
    expect(fleet?.querySelector('[data-slot="activity-run-trigger"]')?.getAttribute("aria-expanded")).toBe("true");
    expect(fleet?.querySelector('#run-agent')?.getAttribute("aria-current")).toBe("true");
    expect(fleet?.querySelector('#run-hub [role="progressbar"]')?.getAttribute("aria-valuenow")).toBe("20");
  });
  await waitFor(() => expect(scroll).toHaveBeenCalled());
  scroll.mockClear();
  const trigger = document.querySelector<HTMLButtonElement>('#run-fleet > [data-slot="activity-run-trigger"]')!;
  const user = userEvent.setup();
  trigger.focus();
  await user.keyboard("{Enter}");
  expect(trigger.getAttribute("aria-expanded")).toBe("false");
  act(() => activityStore.set((s) => ({ ...s, tab: "events" })));
  act(() => activityStore.set((s) => ({ ...s, tab: "actions" })));
  expect(trigger.getAttribute("aria-expanded")).toBe("false");
  act(() => activityStore.set((s) => ({ ...s })));
  expect(trigger.getAttribute("aria-expanded")).toBe("false");
  expect(scroll).not.toHaveBeenCalled();
  act(() => openActivity("agent"));
  expect(trigger.getAttribute("aria-expanded")).toBe("true");
  await waitFor(() => expect(scroll).toHaveBeenCalled());
  scroll.mockRestore();
});

it("B2.4 groups frozen cached runs and keeps their original order and references", () => {
  const runs = Object.freeze(renderRuns([child(), hub(), parent()]).map((run) => Object.freeze(run)));
  expect(() => groupActivityRuns(runs)).not.toThrow();
  const group = groupActivityRuns(runs)[0]!;
  expect(group.run === runs[2] && group.children[1] === runs[0]).toBe(true);
  expect(runs.map((run) => run.id)).toEqual(["agent", "hub", "fleet"]);
});

it("B2.5 unknown action and event kinds use the operations colour", () => {
  expect(runTopicColor("future-kind")).toBe("var(--primary-text)");
  expect(eventTopicColor("future-kind")).toBe("var(--primary-text)");
  expect(runTopicColor("update")).toBe("var(--cyan)");
  expect(runTopicColor("check-updates")).toBe("var(--info)");
  expect(eventTopicColor("config")).toBe("var(--muted-foreground)");
});

it("B2.7 uses successful checks for the line and processed targets for the bar through partial settlement and retry", () => {
  const batch = { unit: "target", plannedKnown: true, planned: 5, completed: 3, succeeded: 1, failed: 1, skipped: 1, updates: 0 } as const;
  const counts = (bulk: BulkCheckCounts, running: boolean) =>
    formatBulkCheckCounts(bulk, running, (key, values) => key === "separator" ? " · " : `${key} ${values?.count}${key === "checked" ? `/${values?.planned}` : ""}`, true);
  expect(counts(batch, false)).toBe("checked 1/5 · failed 1 · skipped 1");
  expect(bulkCheckProgress(batch)).toBe(60);
  const retry = { ...batch, completed: 0, succeeded: 0, failed: 0, skipped: 0 };
  expect(counts(retry, true)).toBe("checked 0/5");
  expect(bulkCheckProgress(retry)).toBe(0);
  expect(bulkCheckProgress({ ...retry, planned: 0 })).toBeUndefined();
  expect(bulkCheckProgress({ ...retry, plannedKnown: false })).toBeNull();
  expect(counts({ ...retry, plannedKnown: false }, true)).toBe("soFar 0");
});

it("renders check progress as measured, indeterminate or absent according to the mapped plan", async () => {
  setAppLocale("en-US");
  const check = (id: string, bulk: BulkCheckCounts) => mapped(id, "job_run", {
    resourceId: "update-check", resourceType: "job", status: "failed", bulk,
  });
  const empty = { unit: "target", plannedKnown: true, planned: 0, completed: 0, succeeded: 0, failed: 0, skipped: 0, updates: 0 } as const;
  const rows = [
    check("partial", { ...empty, planned: 5, completed: 3, succeeded: 1, failed: 1, skipped: 1 }),
    check("unknown", { ...empty, plannedKnown: false }),
    check("empty", empty),
    mapped("running-unknown", "job_run", { resourceId: "update-check", resourceType: "job", status: "running", bulk: { ...empty, plannedKnown: false } }),
  ];
  const adapter = createDemoAdapter();
  adapter.listActions = async () => rows;
  adapter.subscribeActions = (push) => { push(rows); return () => {}; };
  openActivity();
  renderWithApp(<ActivityCenter />, adapter);
  await waitFor(() => {
    const row = (id: string) => document.getElementById(`run-${id}`);
    expect(row("partial")?.querySelector('[data-slot="scan-result"]')?.textContent).toBe("1 of 5 checked · 1 failed · 1 skipped");
    expect(row("partial")?.querySelector('[role="progressbar"]')?.getAttribute("aria-valuenow")).toBe("60");
    // Only a running check with an unknown plan shows the indeterminate track; a settled one shows none (S2 review R1).
    expect(row("running-unknown")?.querySelector('[role="progressbar"] [data-indeterminate]') !== null).toBe(true);
    expect(row("unknown")?.querySelector('[role="progressbar"]') === null).toBe(true);
    expect(row("empty")?.querySelector('[role="progressbar"]') === null).toBe(true);
    expect(row("empty")?.querySelector('[data-slot="scan-result"]')?.textContent).toBe("0 of 0 checked");
  });
});

it("S4-R1 a hidden actions tab keeps its collapse state but drops expanded run bodies and their detail reads", async () => {
  const adapter = createDemoAdapter();
  adapter.listActions = async () => [hub()];
  adapter.subscribeActions = (push) => { push([hub()]); return () => {}; };
  let live = 0;
  const observe = adapter.observeActionDetail!.bind(adapter);
  adapter.observeActionDetail = (host, id, listener) => { live++; const off = observe(host, id, listener); return () => { live--; off(); }; };
  openActivity("hub");
  renderWithApp(<ActivityCenter />, adapter);
  await waitFor(() => expect(live).toBe(1));
  const trigger = document.querySelector<HTMLButtonElement>('#run-hub > [data-slot="activity-run-trigger"]')!;
  act(() => activityStore.set((s) => ({ ...s, tab: "events" })));
  expect([live, trigger.getAttribute("aria-expanded")]).toEqual([0, "true"]);
  act(() => activityStore.set((s) => ({ ...s, tab: "actions" })));
  await waitFor(() => expect(live).toBe(1));
});
