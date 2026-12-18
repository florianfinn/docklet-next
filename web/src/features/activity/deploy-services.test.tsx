// Source: docklet-next/issues/655
// Revision: 855c6a7f46fb9a7e2f4c3cc875b9f6e6d70e405d
// Retrieved: 2026-11-26
// License: Apache-2.0
// Deviations: Original per-service deploy stage projection and behavioural coverage; optional build plans and four-column presentation.

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router";
import { IntlProvider } from "use-intl";
import { afterEach, describe, expect, it } from "vitest";

import { catalogs } from "@/app/i18n/catalog";
import { AdapterProvider } from "@/data/AdapterProvider";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { activity, detail, type Activity } from "@/data/http/activity-reader.test-support";
import { mapActivityDetail, mapActivitySummary } from "@/data/http/map-dto";
import { envelope, response, RUN_ID, runtimeDetail, runtimeFixture, snapshot } from "@/data/http/runtime-commands.test-support";
import { renderRun, type CodedActionRun } from "@/data/message-code";
import { AdapterContext } from "@/data/use-adapter";
import { uiStyleStore } from "@/shared/preferences/ui-style-store";
import { TooltipProvider } from "@/shared/ui/tooltip";
import { ActionDialog } from "./ActionDialog";
import { actionDialogStore, openActionDialog } from "./action-dialog-store";
import { deployServicesOf, parseDeployServices, serviceSegments, serviceSummary, type DeployServiceRow } from "./deploy-services";
import { ServiceProgress } from "./ServiceProgress";
import { RunFocusBody } from "./RunFocus";

afterEach(() => { actionDialogStore.reset(); uiStyleStore.reset(); localStorage.clear(); });

const services = { v: 1, services: [
  { name: "app", check: true, pull: { layersDone: 1, layersTotal: 4, bytesDone: 41_234_567, bytesTotal: 312_456_789 } },
  { name: "db", check: false, create: "done", start: "done", health: "done" },
  { name: "web", build: "running" },
  { name: "worker", pull: { layersDone: 2, layersTotal: 2 }, create: "done", start: "error" },
] };
const row = (status: Activity["status"] = "running", step = "pull", deployServices: unknown = services): Activity => ({ ...activity("good"), status, step, metadata: { deployServices } });
const states = (r: DeployServiceRow, status: "running" | "succeeded" | "failed" | "cancelled", prepared = false) => serviceSegments(r, { status }, prepared).map((s) => s.state).join(" ");

describe("parseDeployServices", () => {
  it("copies valid rows and hides the whole projection for any invalid row", () => {
    expect(parseDeployServices(services)?.rows.map((r) => r.name)).toEqual(["app", "db", "web", "worker"]);
    expect(parseDeployServices({ ...services, truncated: true })?.truncated).toBe(true);
    for (const invalid of [undefined, null, [], { ...services, v: 2 }, { ...services, truncated: false }, { ...services, prepared: false }, { v: 1, services: [{ name: "a", completed: false }] }, { v: 1, services: [] },
      { v: 1, services: Array.from({ length: 65 }, (_, i) => ({ name: `svc-${i}` })) },
      { v: 1, services: [{ name: "" }] }, { v: 1, services: [{ name: "x".repeat(257) }] }, { v: 1, services: [{ name: "a", check: "yes" }] },
      { v: 1, services: [{ name: "a", start: "skipped" }] }, { v: 1, services: [{ name: "a", pull: { layersDone: 3, layersTotal: 2 } }] },
      { v: 1, services: [{ name: "a", pull: { layersDone: 0, layersTotal: 0 } }] }, { v: 1, services: [{ name: "a", pull: { layersDone: 1.5, layersTotal: 2 } }] }]) {
      expect(parseDeployServices(invalid)).toBeUndefined();
    }
    expect(parseDeployServices({ v: 1, services: [{ name: "a", pull: { layersDone: 1, layersTotal: 2, bytesDone: 5, bytesTotal: 4 } }] })?.rows[0]?.pull).toEqual({ layersDone: 1, layersTotal: 2 });
  });

  it("keeps rows after settlement but never for unknown outcomes or other run types", () => {
    const view = (activityRow: Activity) => (mapActivityDetail({ ...detail("good"), activity: activityRow }) as { deployServices?: unknown }).deployServices;
    expect(view(row("success", "deploy"))).toBeDefined();
    expect(view({ ...row(), type: "project_update" })).toBeDefined();
    expect(view({ ...row(), type: "container_start" })).toBeUndefined();
    const settled = renderRun(mapActivitySummary(row("success", "deploy")), "en-US");
    expect(deployServicesOf(settled)?.prepared).toBe(true);
    const running = renderRun(mapActivitySummary(row()), "en-US");
    expect(deployServicesOf(running)?.prepared).toBe(false);
    expect(deployServicesOf(renderRun(mapActivitySummary(row("running", "pull", { ...services, prepared: true })), "en-US"))?.prepared).toBe(true);
    expect(deployServicesOf({ ...settled, outcomeState: "unknown" })).toBeUndefined();
    expect((mapActivitySummary({ ...row(), metadata: undefined }) as { deployServices?: unknown }).deployServices).toBeUndefined();
  });
});

describe("serviceSegments", () => {
  it("derives pending, skipped and running stages from observations", () => {
    expect(states({ name: "a" }, "running")).toBe("pending pending pending pending pending");
    expect(states({ name: "a" }, "running", true)).toBe("skipped skipped pending pending pending");
    expect(states({ name: "a", start: "running" }, "running")).toBe("skipped skipped skipped running pending");
    expect(states({ name: "a", pull: { layersDone: 1, layersTotal: 2 } }, "running")).toBe("running pending pending pending pending");
    expect(states({ name: "a", pull: { layersDone: 1, layersTotal: 2 } }, "cancelled")).toBe("interrupted pending pending pending pending");
    expect(states({ name: "a", pull: { layersDone: 1, layersTotal: 2 } }, "running", true)).toBe("interrupted skipped pending pending pending");
    expect(states({ name: "a", pull: { layersDone: 1, layersTotal: 2 }, start: "done", health: "done" }, "failed")).toBe("interrupted skipped skipped done done");
    expect(states({ name: "a", start: "running" }, "failed")).toBe("skipped skipped skipped interrupted pending");
    expect(states({ name: "a", start: "done", health: "running" }, "failed")).toBe("skipped skipped skipped done interrupted");
    expect(states({ name: "a", create: "done", start: "error" }, "failed")).toBe("skipped skipped done error pending");
    expect(states({ name: "a", check: false, start: "done", health: "done" }, "running")).toBe("skipped skipped skipped done skipped");
    expect(states({ name: "a", start: "done" }, "succeeded")).toBe("skipped skipped skipped done skipped");
    expect(serviceSegments({ name: "a", pull: { layersDone: 1, layersTotal: 4, bytesDone: 30, bytesTotal: 120 } }, { status: "running" }, false)[0]?.fraction).toBe(0.25);
  });

  it("projects only the second pin attempt's own download in the five stage positions", () => {
    // Reporter output from TestDeployServiceSecondPinPublishesFirstFrameBeforeFlush.
    const live = { v: 1, builds: true, plan: true, services: [
      { check: true, image: "pulled", name: "app", pull: { layersDone: 1, layersTotal: 1 } },
      { name: "builder", planBuild: true },
      { check: false, name: "worker", pull: { bytesDone: 5, bytesTotal: 20, layersDone: 0, layersTotal: 1 } },
    ] };
    // Reporter output from TestDeployServiceSharedPinFailureKeepsRowsSeparate.
    const failed = { v: 1, services: [
      { image: "pulled", name: "app", pull: { layersDone: 1, layersTotal: 1 } },
      { name: "worker" },
    ] };
    const project = (status: Activity["status"], metadata: unknown, name: string) => {
      const run = renderRun(mapActivitySummary({ ...row(status, "pull", metadata), type: "project_update" }), "en-US");
      const data = deployServicesOf(run)!;
      return serviceSegments(data.services.rows.find((row) => row.name === name)!, run, data.prepared, data.services.plan);
    };
    expect(project("running", live, "app")[0]).toEqual({ stage: "pull", state: "done" });
    expect(project("running", live, "worker")).toEqual([
      { stage: "pull", state: "running", fraction: 0.25 },
      { stage: "build", state: "skipped" },
      { stage: "create", state: "pending" },
      { stage: "start", state: "pending" },
      { stage: "health", state: "skipped" },
    ]);
    expect(project("failed", failed, "worker")[0]).toEqual({ stage: "pull", state: "skipped" });
  });

  it("names the end state without claiming health that Compose did not declare", () => {
    const summary = (r: DeployServiceRow, status: "running" | "succeeded" | "failed" = "running") => serviceSummary(r, serviceSegments(r, { status }, true), { status }).kind;
    expect(summary({ name: "a", check: true, start: "done", health: "done" })).toBe("healthy");
    expect(summary({ name: "a", start: "done", health: "done" })).toBe("ready");
    expect(summary({ name: "a", check: false, start: "done", health: "done" })).toBe("running");
    expect(summary({ name: "a", start: "done", health: "running" })).toBe("waiting");
    expect(summary({ name: "a", create: "error" })).toBe("failed");
    expect(summary({ name: "a" }, "failed")).toBe("notReached");
    // A partial preliminary pull never turns a service that reached ready into a failure.
    expect(summary({ name: "a", pull: { layersDone: 1, layersTotal: 2 }, start: "done", health: "done" }, "failed")).toBe("ready");
    expect(summary({ name: "a", start: "done", health: "running" }, "failed")).toBe("interrupted");
    expect(summary({ name: "a", start: "running" }, "failed")).toBe("interrupted");
    expect(summary({ name: "a", start: "done", health: "done", completed: true }, "succeeded")).toBe("completed");
    expect(summary({ name: "a", check: false, start: "done", health: "done", completed: true }, "succeeded")).toBe("completed");
    expect(summary({ name: "a", check: false, start: "done", health: "done", completed: true }, "failed")).toBe("completed");
    expect(summary({ name: "a", check: false, start: "done", health: "error", completed: true }, "failed")).toBe("failed");
    // A disabled healthcheck stays dashed, except when Compose confirmed the wait failed.
    expect(states({ name: "a", check: false, start: "done", health: "error" }, "failed")).toBe("skipped skipped skipped done error");
    expect(summary({ name: "a", check: false, start: "done", health: "error" }, "failed")).toBe("failed");
  });
});

function wrap(locale: "en-US" | "de", ui: ReactNode) {
  return render(<AdapterProvider adapter={createDemoAdapter()}><IntlProvider locale={locale} messages={catalogs[locale]}><TooltipProvider><MemoryRouter>{ui}</MemoryRouter></TooltipProvider></IntlProvider></AdapterProvider>);
}

it.each(["en-US", "de"] as const)("%s focus shows one row per service with a duration and finished fraction", (locale) => {
  const run = renderRun(mapActivitySummary(row()), locale);
  const view = wrap(locale, <RunFocusBody run={run} now={Date.parse(run.startedAt) + 61_000} />);
  try {
    const list = view.container.querySelector('[data-slot="service-progress"]');
    expect(list?.querySelectorAll("[data-service]")).toHaveLength(4);
    const app = list?.querySelector('[data-service="app"]');
    expect(app?.getAttribute("data-summary")).toBe("pulling");
    expect(app?.textContent).toContain(locale === "de" ? "Download 13 %" : "Download 13%");
    expect(app?.textContent).toContain("39 MB / 298 MB");
    expect(app?.querySelector('[data-stage="pull"] [data-slot="service-fill"]')?.getAttribute("style")).toContain("width: 13%");
    expect(list?.querySelector('[data-service="db"] [data-stage="health"]')?.getAttribute("data-state")).toBe("skipped");
    expect(list?.querySelector('[data-service="web"]')?.getAttribute("data-summary")).toBe("building");
    expect(list?.querySelector('[data-service="worker"]')?.getAttribute("data-summary")).toBe("failed");
    expect(list?.querySelector('[data-service="db"] [data-slot="service-stages-text"]')?.textContent).toBe(locale === "de"
      ? "Download: übersprungen, Build: übersprungen, Erstellen: erledigt, Start: erledigt, Health: übersprungen"
      : "Download: skipped, Build: skipped, Create: done, Start: done, Health: skipped");
    const status = view.container.querySelector('[data-slot="run-status-block"]');
    expect(status?.textContent).toContain("61 s");
    expect(status?.querySelector('[data-slot="service-fraction"]')?.textContent).toBe(locale === "de" ? "1 von 4 Diensten fertig" : "1 of 4 services finished");
    expect(view.container.querySelector('[data-fact="services"]') === null).toBe(true);
  } finally { view.unmount(); }
});

it("keeps the aggregate key figures when an older agent sends no rows", () => {
  const run = renderRun(mapActivitySummary({ ...row(), metadata: undefined }), "en-US");
  const view = wrap("en-US", <RunFocusBody run={run} now={0} />);
  try {
    expect(view.container.querySelector('[data-slot="service-progress"]') === null).toBe(true);
    expect(view.container.querySelector('[data-fact="services"]') !== null).toBe(true);
  } finally { view.unmount(); }
});

it.each(["timeline", "console"] as const)("%s dialog design renders the service rows", async (design) => {
  const f = runtimeFixture();
  f.state.run = snapshot("edge", { outcomeState: "known", type: "project_redeploy", resourceType: "stack", step: "deploy", metadata: { deployServices: services } } as Partial<ReturnType<typeof snapshot>>);
  f.state.read = () => envelope(runtimeDetail(f.state.run));
  f.state.activity = (url: URL) => url.pathname.endsWith("/activities") ? response({ success: true, data: [f.state.run], pagination: { totalItems: 1 } }) : envelope(runtimeDetail(f.state.run));
  const coded = mapActivitySummary(f.state.run as Activity);
  uiStyleStore.set((s) => ({ ...s, actionDialogDesign: design }));
  openActionDialog(RUN_ID);
  const adapter = { ...f.adapter, listActions: async () => [coded], subscribeActions: (push: (runs: CodedActionRun[]) => void) => { push([coded]); return () => {}; } };
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(<QueryClientProvider client={queryClient}><AdapterContext.Provider value={adapter}>
    <IntlProvider locale="en-US" messages={catalogs["en-US"]} timeZone="UTC"><TooltipProvider><MemoryRouter><ActionDialog /></MemoryRouter></TooltipProvider></IntlProvider>
  </AdapterContext.Provider></QueryClientProvider>);
  try {
    const dialog = await screen.findByRole("dialog");
    // The dialog shell mounts before the asynchronous activity detail publishes its service rows.
    await waitFor(() => expect(dialog.querySelectorAll('[data-slot="service-progress"] [data-service]')).toHaveLength(4));
    const facts = dialog.querySelector('[data-slot="dialog-facts"]');
    expect(facts?.hasAttribute("data-compact")).toBe(true);
    expect(facts?.textContent).toMatch(/^\d+ s · Example /);
  } finally { view.unmount(); queryClient.clear(); f.helper.reset(); }
});

it("shows a settled one-shot completion and keeps long lists scrollable", () => {
  const rows = { v: 1, prepared: true, services: [{ name: "migrate", check: false, start: "done", health: "done", completed: true }, ...Array.from({ length: 30 }, (_, i) => ({ name: `svc-${i}`, start: "done" }))] };
  const run = renderRun(mapActivitySummary(row("success", "deploy", rows)), "en-US");
  const view = wrap("en-US", <RunFocusBody run={run} now={0} />);
  try {
    const migrate = view.container.querySelector('[data-service="migrate"]');
    expect(migrate?.getAttribute("data-summary")).toBe("completed");
    expect(migrate?.textContent).toContain("Completed");
    expect(view.container.querySelector('[data-slot="service-list"]')?.className.includes("overflow-y-auto")).toBe(true);
  } finally { view.unmount(); }
});

it.each(["running", "success"] as const)("D1 image-only known plan omits Build while %s", (status) => {
  const metadata = { v: 1, plan: true, services: [{ name: "app" }] };
  const parsed = parseDeployServices(metadata)!;
  expect(parsed.plan).toBe(true);
  expect(serviceSegments(parsed.rows[0]!, { status: status === "success" ? "succeeded" : status }, false, parsed.plan)).toHaveLength(5);
  const view = wrap("en-US", <RunFocusBody run={renderRun(mapActivitySummary(row(status, "pull", metadata)), "en-US")} now={0} />);
  try {
    const progress = view.container.querySelector('[data-slot="service-progress"]')!;
    expect(progress.querySelector('[data-stage="build"]') === null).toBe(true);
    expect(progress.querySelector("ol")?.classList.contains("grid-cols-4")).toBe(true);
    expect(progress.querySelector('[data-stage="pull"]')?.parentElement?.textContent).toContain("Download");
    expect(progress.querySelector('[data-slot="service-stages-text"]')?.textContent?.includes("Build")).toBe(false);
  } finally { view.unmount(); }
});

it("D2 mixed plans skip image-only builds before preparation; observed builds win", () => {
  const parsed = parseDeployServices({ v: 1, plan: true, services: [{ name: "app" }, { name: "builder", planBuild: true }] })!;
  expect(serviceSegments(parsed.rows[0]!, { status: "running" }, false, parsed.plan)[1]?.state).toBe("skipped");
  expect(serviceSegments(parsed.rows[1]!, { status: "running" }, false, parsed.plan)[1]?.state).toBe("pending");
  expect(serviceSegments({ name: "app", build: "running" }, { status: "running" }, false, true)[1]?.state).toBe("running");
});

it.each([
  { v: 1, plan: true, services: [{ name: "app" }, { name: "builder", planBuild: true }] },
  { v: 1, plan: true, services: [{ name: "app", build: "running" }] },
])("D2/D3 planned or observed builds keep five columns: %j", (metadata) => {
  const view = wrap("en-US", <RunFocusBody run={renderRun(mapActivitySummary(row("running", "pull", metadata)), "en-US")} now={0} />);
  try {
    expect(view.container.querySelector('[data-service="app"] ol')?.classList.contains("grid-cols-5")).toBe(true);
    expect(view.container.querySelector('[data-slot="service-stages-text"]')?.textContent).toContain("Build");
  } finally { view.unmount(); }
});

it.each([false, null, 0, 1, "true", {}, []])("D4 rejects invalid plan markers: %j", (invalid) => {
  expect(parseDeployServices({ v: 1, plan: invalid, services: [{ name: "app" }] })).toBeUndefined();
  expect(parseDeployServices({ v: 1, services: [{ name: "app", planBuild: invalid }] })).toBeUndefined();
});

it("validates all image outcomes and preserves old producer rows", () => {
 const old = { v: 1, services: [{ name: "app" }] };
 expect(parseDeployServices(old)?.rows).toEqual([{ name: "app" }]);
 for (const image of ["pulled", "current", "present", "never", "sibling", "build"]) {
  expect(parseDeployServices({ v: 1, services: [{ name: "app", image }] })?.rows[0]).toEqual({ name: "app", image });
 }
 for (const image of ["unknown", false, null, 1]) expect(parseDeployServices({ v: 1, services: [{ name: "app", image }] })).toBeUndefined();
});
it.each(["en-US", "de"] as const)("%s shows the image reason on its service row", (locale) => {
 const run = renderRun(mapActivitySummary(row("success", "deploy", { v: 1, services: [{ name: "app", image: "current" }] })), locale);
 const view = wrap(locale, <RunFocusBody run={run} now={Date.parse(run.startedAt)} />);
 expect(view.container.querySelector('[data-slot="service-image-reason"]')?.textContent).toBe(locale === "de" ? "Image unverändert" : "Image unchanged");
 view.unmount();
});

it.each(["en-US", "de"] as const)("%s summarises image outcomes above the rows", (locale) => {
 const services = [{ name: "a", image: "pulled" }, { name: "b", image: "current" }, { name: "c", image: "pulled" }, { name: "d", image: "build" }, { name: "e" }];
 const run = renderRun(mapActivitySummary(row("success", "deploy", { v: 1, services })), locale);
 const view = wrap(locale, <RunFocusBody run={run} now={Date.parse(run.startedAt)} />);
 expect(view.container.querySelector('[data-slot="image-summary"]')?.textContent).toBe(locale === "de" ? "Neues Image: 2 · Image unverändert: 1 · Lokal gebaut: 1" : "New image: 2 · Image unchanged: 1 · Built locally: 1");
 view.unmount();
 const plain = renderRun(mapActivitySummary(row("success", "deploy", { v: 1, services: [{ name: "a" }] })), locale);
 const without = wrap(locale, <RunFocusBody run={plain} now={Date.parse(plain.startedAt)} />);
 expect(without.container.querySelector('[data-slot="image-summary"]') === null).toBe(true);
 without.unmount();
});

it("validates wait failure values and exit codes without changing old rows", () => {
 for (const failure of ["unhealthy", "exited", "timeout"] as const) {
  const row = { name: "app", failure, ...(failure === "exited" ? { exitCode: 7 } : {}) };
  expect(parseDeployServices({ v: 1, services: [row] })?.rows).toEqual([row]);
 }
 for (const row of [{ name: "app", failure: "unknown" }, { name: "app", failure: null }, { name: "app", exitCode: 1 }, { name: "app", failure: "timeout", exitCode: 1 }, ...[-1, 1.5, "1"].map((exitCode) => ({ name: "app", failure: "exited", exitCode }))]) {
  expect(parseDeployServices({ v: 1, services: [row] })).toBeUndefined();
 }
});
it("reads a one-shot timeout as not completed and validates the flag", () => {
 expect(parseDeployServices({ v: 1, services: [{ name: "job", failure: "timeout", oneShot: true }] })?.rows).toEqual([{ name: "job", failure: "timeout", oneShot: true }]);
 expect(parseDeployServices({ v: 1, services: [{ name: "job", oneShot: false }] })).toBeUndefined();
 for (const locale of ["en-US", "de"] as const) {
  const run = renderRun(mapActivitySummary(row("failed", "deploy", { v: 1, services: [{ name: "job", health: "running", failure: "timeout", oneShot: true }] })), locale);
  const view = wrap(locale, <RunFocusBody run={run} now={Date.parse(run.startedAt)} />);
  expect(view.container.querySelector('[data-service="job"]')?.getAttribute("data-summary")).toBe("notCompleted");
  expect(view.container.querySelector('[data-service="job"]')?.textContent).toContain(locale === "de" ? "Nicht rechtzeitig abgeschlossen" : "Not completed in time");
  view.unmount();
 }
});
it.each(["unhealthy", "exited", "timeout"] as const)("renders %s with a failed health segment", (failure) => {
 const run = renderRun(mapActivitySummary(row("failed", "deploy", { v: 1, services: [{ name: "app", health: "running", failure, ...(failure === "exited" ? { exitCode: 7 } : {}) }] })), "en-US");
 const view = wrap("en-US", <RunFocusBody run={run} now={Date.parse(run.startedAt)} />);
 expect(view.container.querySelector('[data-service="app"] [data-stage="health"]')?.getAttribute("data-state")).toBe("error");
 expect(view.container.querySelector('[data-service="app"]')?.textContent).toContain({ unhealthy: "Unhealthy", exited: "Exited (code 7)", timeout: "Not healthy in time" }[failure]);
 view.unmount();
});

it("keeps the build column for a truncated plan whose building service is hidden", () => {
  const metadata = { v: 1, plan: true, builds: true, truncated: true, services: Array.from({ length: 64 }, (_, i) => ({ name: `app-${i}` })) };
  expect(parseDeployServices(metadata)?.builds).toBe(true);
  for (const builds of [false, null, 1, "true"]) expect(parseDeployServices({ ...metadata, builds })).toBeUndefined();
  const run = renderRun(mapActivitySummary(row("running", "deploy", metadata)), "en-US");
  const view = wrap("en-US", <RunFocusBody run={run} now={Date.parse(run.startedAt)} />);
  expect(view.container.querySelector('[data-slot="service-progress"] .grid-cols-5') !== null).toBe(true);
  expect(view.container.querySelectorAll('[data-stage="build"]').length).toBe(64);
  view.unmount();
});

it.each([false, true])("N3 plan-less legacy projection keeps Build only in non-flat presentation (flat=%s)", (flat) => {
   const run = renderRun(mapActivitySummary(row("running", "pull", { v: 1, services: [{ name: "app" }] })), "en-US");
   const view = wrap("en-US", <ServiceProgress run={run} flat={flat} />);
   expect(view.container.querySelector('[data-stage="build"]') !== null).toBe(!flat);
   view.unmount();
 });
