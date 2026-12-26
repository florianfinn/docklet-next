// Source: docklet-next/issues/859
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 status block regression coverage.

import { act, cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import type { ActionDetailState } from "@/data/adapter";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { at, detail, type Activity } from "@/data/http/activity-reader.test-support";
import { mapActivityDetail } from "@/data/http/map-dto";
import { RUN_ID, runtimeDetail, snapshot } from "@/data/http/runtime-commands.test-support";
import { mapRuntime } from "@/data/http/runtime-mapping";
import { renderRun } from "@/data/message-code";
import { uiStyleStore } from "@/shared/preferences/ui-style-store";
import { renderWithApp } from "@/test/render";
import { ActionDialog } from "./ActionDialog";
import { actionDialogStore, openActionDialog } from "./action-dialog-store";
import { RunFocusBody } from "./RunFocus";

const services = { v: 1, plan: true, prepared: true, services: [
  { name: "app", image: "current", check: true, create: "done", start: "done", health: "done" },
  { name: "worker", create: "done", start: "running" },
] };
const wireSteps = [
  { id: "pull", name: "pull", status: "success" as const, startedAt: at, endedAt: at },
  { id: "deploy", name: "deploy", status: "running" as const, startedAt: at },
];

afterEach(() => {
  cleanup(); actionDialogStore.reset(); uiStyleStore.reset(); setAppLocale("de"); localStorage.clear();
});

it("B2.1 keeps a truncated projection without a fraction and hides absent, invalid and unknown rows", () => {
  setAppLocale("en-US");
  const wire = detail("direct");
  const run = (metadata?: unknown, outcomeState: Activity["outcomeState"] = "known") => renderRun(mapActivityDetail({
    ...wire, stepTrace: wireSteps, activity: { ...wire.activity, outcomeState, cancelRequested: false, metadata: { deployServices: metadata } },
  }), "en-US");
  const renderBody = (metadata?: unknown, outcome?: Activity["outcomeState"]) => <RunFocusBody run={run(metadata, outcome)} now={Date.parse(at)} />;
  const view = renderWithApp(renderBody(services));
  const block = () => view.container.querySelector('[data-slot="run-status-block"]');
  expect(block()?.textContent).toContain("Step 2 of 2· 1 of 2 services finished· 1 s");
  expect(block()?.querySelector('[data-service="worker"] [data-stage="start"] [data-variant="travel"]') !== null).toBe(true);
  expect(block()?.querySelector('[data-slot="step-track"] [data-variant="travel"]') !== null).toBe(true);
  expect(block()?.querySelector('[data-stage="build"]') === null).toBe(true);
  view.unmount();

  for (const [metadata, outcome, expectedRows] of [
    [{ ...services, truncated: true }, "known", 2],
    [undefined, "known", 0],
    [{ ...services, services: [{ name: "app", start: "bad-state" }] }, "known", 0],
    [services, "unknown", 0],
  ] as const) {
    const current = renderWithApp(renderBody(metadata, outcome));
    const status = current.container.querySelector('[data-slot="run-status-block"]');
    expect(status?.querySelectorAll("[data-service]").length).toBe(expectedRows);
    expect(status?.querySelector('[data-slot="service-fraction"]') === null).toBe(true);
    current.unmount();
  }
});

it("B2.2 a mounted focus dialog replaces the headline and controls from live detail settlement", async () => {
  setAppLocale("en-US");
  uiStyleStore.set((state) => ({ ...state, actionDialogDesign: "focus" }));
  const wire = snapshot("0", { type: "project_redeploy", resourceType: "stack", metadata: { deployServices: services } });
  const running = mapRuntime(wire, "0", RUN_ID, runtimeDetail(wire, { stepTrace: wireSteps }), { canCancel: true });
  const failedWire: typeof wire = { ...wire, status: "failed", endedAt: "2026-10-18T10:00:02Z", messageCode: "runtime.failed", error: "Runtime workflow or output failed; effects unverified" };
  const failed = mapRuntime(failedWire, "0", RUN_ID, runtimeDetail(failedWire, {
    stepTrace: [wireSteps[0]!, { ...wireSteps[1]!, status: "failed" }],
  }), { canCancel: true });
  const adapter = createDemoAdapter();
  adapter.listActions = async () => [running];
  adapter.subscribeActions = (push) => { push([running]); return () => {}; };
  const holder: { push?: (state: ActionDetailState) => void } = {};
  adapter.observeActionDetail = (_, __, push) => {
    holder.push = push;
    push({ status: "ready", run: running });
    return () => {};
  };
  adapter.cancelRuntimeRun = vi.fn();
  openActionDialog(RUN_ID);
  renderWithApp(<ActionDialog />, adapter);
  const element = await screen.findByRole("dialog");
  const dialog = within(element);
  const cancel = await dialog.findByRole("button", { name: "Request cancel" });
  expect(cancel.closest('[data-slot="run-status-block"]') !== null).toBe(true);
  // The run is followed live, so a confirmed active run needs no manual read.
  expect(dialog.queryByRole("button", { name: "Refresh run" }) === null).toBe(true);
  const withoutRights = { ...running, runtime: { ...running.runtime, canCancel: undefined, permissionsUnavailable: true } };
  act(() => holder.push!({ status: "ready", run: withoutRights }));
  expect(dialog.getByRole("button", { name: "Refresh run" }) !== null).toBe(true);

  act(() => holder.push!({ status: "ready", run: failed }));
  expect(element.querySelector('[data-slot="run-status-block"] [role="status"]')?.textContent).toBe("Error at Deploy");
  expect(dialog.queryByRole("button", { name: "Request cancel" }) === null).toBe(true);
  expect(dialog.queryByRole("button", { name: "Refresh run" }) === null).toBe(true);
  expect(adapter.cancelRuntimeRun).not.toHaveBeenCalled();
});

it("B2.6 Direct and Edge details show the same projected service stages and fraction", () => {
  setAppLocale("en-US");
  // The runner projects the same observed steps and prepared service metadata through both transports.
  const snapshotView = (host: string) => {
    const wire = snapshot(host, { type: "project_redeploy", resourceType: "stack", outcomeState: "known", metadata: { deployServices: services } });
    const run = renderRun(mapRuntime(wire, host, RUN_ID, runtimeDetail(wire, { stepTrace: wireSteps })), "en-US");
    const view = renderWithApp(<RunFocusBody run={run} now={Date.parse(at)} />);
    const block = view.container.querySelector('[data-slot="run-status-block"]');
    const result = {
      fraction: block?.querySelector('[data-slot="service-fraction"]')?.textContent,
      rows: [...(block?.querySelectorAll("[data-service]") ?? [])].map((row) => [row.getAttribute("data-service"), row.getAttribute("data-summary")]),
    };
    view.unmount();
    return result;
  };
  const direct = snapshotView("direct");
  expect(direct).toEqual({ fraction: "· 1 of 2 services finished", rows: [["app", "healthy"], ["worker", "starting"]] });
  expect(snapshotView("edge")).toEqual(direct);
});

it("only output the reader opened may resize the focus dialog", async () => {
  setAppLocale("en-US");
  const wire = detail("direct");
  const failed = renderRun(mapActivityDetail({
    ...wire, stepTrace: wireSteps, output: [{ timestamp: at, text: "example failure line", stream: "stderr", level: "error" }],
    activity: { ...wire.activity, id: "example-expanded", status: "failed", outcomeState: "known", cancelRequested: false, endedAt: at, error: "Example failure" },
  }), "en-US");
  const view = renderWithApp(<RunFocusBody run={failed} now={Date.parse(at)} fill />);
  const output = () => view.container.querySelector('[data-slot="run-output"]');
  expect([output()?.getAttribute("data-state"), output()?.hasAttribute("data-expanded")]).toEqual(["open", false]);
  expect(output()?.classList.contains("min-h-64")).toBe(true);
  await userEvent.click(view.getByRole("button", { name: "Hide raw output" }));
  expect([output()?.getAttribute("data-state"), output()?.hasAttribute("data-expanded")]).toEqual(["closed", false]);
  // Many service rows fill the fixed frame; the closed row must scroll into view instead of collapsing.
  expect(output()?.classList.contains("shrink-0")).toBe(true);
  await userEvent.click(view.getByRole("button", { name: "Show raw output" }));
  expect([output()?.getAttribute("data-state"), output()?.hasAttribute("data-expanded")]).toEqual(["open", true]);
});
