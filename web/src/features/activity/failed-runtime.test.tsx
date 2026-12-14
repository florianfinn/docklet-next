// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-22
// License: Apache-2.0
// Deviations: Failed runtime DTOs rendered through the actual dialog and toast consumers.

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { IntlProvider } from "use-intl";
import { afterEach, expect, it } from "vitest";

import { catalogs } from "@/app/i18n/catalog";
import { AdapterContext } from "@/data/use-adapter";
import { envelope, RUN_ID, runtimeDetail, runtimeFixture, snapshot } from "@/data/http/runtime-commands.test-support";
import { mapActivityDetail } from "@/data/http/map-dto";
import { renderMessage, renderRun, type CodedActionRun } from "@/data/message-code";
import { uiStyleStore } from "@/shared/preferences/ui-style-store";
import { TooltipProvider } from "@/shared/ui/tooltip";
import { ActionDialog } from "./ActionDialog";
import { actionDialogStore, openActionDialog } from "./action-dialog-store";
import { ActionToastView } from "./ActionToastView";
import failureFrames from "./testdata/runtime-failure-frames.json";
import { RunFocusBody } from "./RunFocus";
import { RunStatusLine } from "./RunFocus";
import { outputViewStore } from "./output-view-store";
import { RunOutput } from "./RunOutput";

const sourceReason = "Runtime workflow or output failed; effects unverified";
const diagnostic = "manifest for registry.example.com/app:1 not found: manifest unknown";
const at = "2026-10-22T12:00:00Z";
const reasons = {
  "en-US": "The workflow or its output failed. Docker effects are unverified. Inspect the output and actual state before another action.",
  de: "Der Ablauf oder seine Ausgabe ist fehlgeschlagen. Die Docker-Auswirkungen sind ungeprüft. Vor einer weiteren Aktion die Ausgabe und den tatsächlichen Zustand prüfen.",
};
afterEach(() => { actionDialogStore.reset(); uiStyleStore.reset(); outputViewStore.reset(); localStorage.clear(); });

it.each(["en-US", "de"] as const)("%s failed runtime dialog localises the coded reason, uses a complete headline and shows executor output", async (locale) => {
  const f = runtimeFixture();
  f.state.run = snapshot("edge", { type: "project_deploy", resourceType: "stack", status: "failed", outcomeState: "known", messageCode: "runtime.failed", error: sourceReason, latestMessage: sourceReason, endedAt: at });
  const detail = runtimeDetail(f.state.run, {
    recovery: { executorState: "failed", executorResultCode: "runtime.failed", releaseAcknowledged: false },
    output: [{ timestamp: at, text: JSON.stringify({ error: diagnostic }), stream: "stderr", level: "error", outputSeq: 1 }],
  });
  f.state.read = () => envelope(detail);
  const coded = await f.adapter.getRuntimeRun!("edge", RUN_ID);
  const run = renderRun(coded, locale);
  // The ordinary activity feed uses the same code mapping as targeted runtime reads.
  expect(renderRun(mapActivityDetail(detail), locale).error).toBe(reasons[locale]);
  expect(run.log).toEqual([reasons[locale]]);
  uiStyleStore.set((s) => ({ ...s, actionDialogDesign: "console" }));
  openActionDialog(RUN_ID);
  const adapter = { ...f.adapter, listActions: async () => [coded], subscribeActions: (push: (runs: CodedActionRun[]) => void) => { push([coded]); return () => {}; } };
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(<QueryClientProvider client={queryClient}><AdapterContext.Provider value={adapter}>
    <IntlProvider locale={locale} messages={catalogs[locale]} timeZone="UTC"><TooltipProvider><MemoryRouter>
      <ActionDialog />
      <ActionToastView run={run} design="bar" detail="full" now={Date.parse(at)} major onClose={() => {}} onOpen={() => {}} />
    </MemoryRouter></TooltipProvider></IntlProvider>
  </AdapterContext.Provider></QueryClientProvider>);
  try {
    const dialog = await screen.findByRole("dialog");
    const status = dialog.querySelector('[role="status"][data-tone="err"]');
    expect(status?.textContent).toBe(locale === "de" ? "Fehlgeschlagen" : "Failed");
    expect(within(dialog).queryAllByText(reasons[locale]).length).toBeGreaterThan(0);
    expect(dialog.textContent).not.toContain(sourceReason);
    expect(dialog.querySelector('[data-slot="run-output"] li[data-stream="stderr"]')?.textContent).toContain(diagnostic);
    expect(dialog.textContent).not.toContain(locale === "de" ? "Noch keine Ausgabe" : "No output yet");
    const toast = view.container.querySelector('[data-slot="action-toast"]');
    expect(toast?.textContent).toContain(reasons[locale]);
    expect(toast?.textContent).not.toContain(locale === "de" ? "Fehler bei" : "Error at");
    expect(f.commands()).toHaveLength(0);
  } finally { view.unmount(); queryClient.clear(); f.helper.reset(); }
});

it.each(["en-US", "de"] as const)("%s failed headline preserves a known step and falls back for an empty label", (locale) => {
  const detail = runtimeDetail(snapshot("0", { status: "failed", messageCode: "runtime.failed", error: sourceReason }), {
    stepTrace: [{ id: "example-step", name: "pull", status: "failed", startedAt: at }],
  });
  const run = renderRun(mapActivityDetail(detail), locale);
  const view = render(<IntlProvider locale={locale} messages={catalogs[locale]}><RunStatusLine run={run} /></IntlProvider>);
  expect(screen.getByRole("status").textContent).toBe(locale === "de" ? "Fehler bei pull" : "Error at pull");
  view.rerender(<IntlProvider locale={locale} messages={catalogs[locale]}><RunStatusLine run={{ ...run, steps: run.steps.map((step) => ({ ...step, label: " " })) }} /></IntlProvider>);
  expect(screen.getByRole("status").textContent).toBe(locale === "de" ? "Fehlgeschlagen" : "Failed");
  view.unmount();
});

it.each(["en-US", "de"] as const)("%s runtime reason rendering covers coded failure, interruption and cancellation", (locale) => {
  for (const [code, key] of [["runtime.failed", "failedBody"], ["runtime.interrupted", "interruptedBody"], ["runtime.cancelled", "cancelledBody"]] as const) {
    expect(renderMessage({ code, params: {}, sourceText: sourceReason }, locale)).toBe(catalogs[locale].activity.runtime[key]);
  }
  const detail = runtimeDetail(snapshot("0", { status: "failed", error: "example uncoded error" }));
  expect(renderRun(mapActivityDetail(detail), locale).error).toBe("example uncoded error");
});

it.each(["en-US", "de"] as const)("%s producer failure reaches dialog, stack progress and toast without raw JSON", async (locale) => {
  const reason = catalogs[locale].images.errors["update_target-changed"];
  const detail = runtimeDetail(snapshot("edge", { type: "project_update", resourceType: "stack", resourceId: "project", status: "failed", outcomeState: "known", error: "The operation could not be completed.", imageLifecycle: { runId: RUN_ID, verified: false, volumeDataIncluded: false, code: "update.target-changed" } }), {
    output: failureFrames.map((text, i) => ({ timestamp: at, text, stream: "stderr" as const, level: "error" as const, outputSeq: i + 1 })),
  });
  const run = renderRun(mapActivityDetail(detail), locale);
  expect(run.error).toBe(reason);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const f = runtimeFixture();
  const view = render(<QueryClientProvider client={client}><AdapterContext.Provider value={f.adapter}>
    <IntlProvider locale={locale} messages={catalogs[locale]} timeZone="UTC"><TooltipProvider><MemoryRouter>
      <RunFocusBody run={run} now={Date.parse(at)} outputOpen />
      <ActionToastView run={run} design="bar" detail="full" now={Date.parse(at)} major onClose={() => {}} onOpen={() => {}} />
    </MemoryRouter></TooltipProvider></IntlProvider>
  </AdapterContext.Provider></QueryClientProvider>);
  try {
    // Timeline and console keep failed output open; only the status-block surfaces collapse it (S2 review R2).
    const consoleView = render(<QueryClientProvider client={client}><AdapterContext.Provider value={f.adapter}><IntlProvider locale={locale} messages={catalogs[locale]} timeZone="UTC"><TooltipProvider><MemoryRouter><RunOutput run={{ ...run, id: `${run.id}-console` }} defaultOpen fill /></MemoryRouter></TooltipProvider></IntlProvider></AdapterContext.Provider></QueryClientProvider>);
    expect(consoleView.container.querySelector('[data-slot="run-output"]')?.getAttribute("data-state")).toBe("open");
    consoleView.unmount();
    const errorBox = view.container.querySelector('[data-slot="dialog-error"]');
    expect(errorBox?.textContent).toContain(reason);
    expect(errorBox?.textContent).not.toContain('{"error":');
    expect(errorBox?.textContent).not.toContain("The operation could not be completed.");
    const output = view.container.querySelector<HTMLElement>('[data-slot="run-output"]')!;
    expect(output.getAttribute("data-state")).toBe("closed");
    expect(output.textContent).not.toContain("synthetic uncoded failure");
    const user = userEvent.setup();
    await user.click(within(output).getByRole("button", { name: catalogs[locale].activity.output.show }));
    expect(output.getAttribute("data-state")).toBe("open");
    expect(within(output).getByText("synthetic uncoded failure").textContent).toBe("synthetic uncoded failure");
    const toast = view.container.querySelector('[data-slot="action-toast"]');
    expect(toast?.textContent).toContain(reason);
    expect(toast?.textContent).not.toContain('{"error":');
    expect(view.container.querySelector('[data-slot="run-focus"]')?.textContent).not.toContain('{"error":');
  } finally { view.unmount(); client.clear(); f.helper.reset(); }
});

it("an unconfirmed failed run opens raw output despite a specific code and preserves an explicit toggle across surfaces", async () => {
  const detail = runtimeDetail(snapshot("edge", { type: "project_update", status: "failed", error: "The operation could not be completed.", imageLifecycle: { runId: RUN_ID, verified: false, volumeDataIncluded: false, code: "update.target-changed" } }), {
    output: [{ timestamp: at, text: diagnostic, stream: "stderr", level: "error", outputSeq: 1 }],
  });
  const coded = mapActivityDetail(detail);
  const run = renderRun(coded, "en-US");
  const f = runtimeFixture();
  const client = new QueryClient();
  const surface = (focus: boolean) => <QueryClientProvider client={client}><AdapterContext.Provider value={f.adapter}>
    <IntlProvider locale="en-US" messages={catalogs["en-US"]}><TooltipProvider><MemoryRouter>
      {focus ? <RunFocusBody run={run} now={Date.parse(at)} /> : <RunOutput run={run} defaultOpen />}
    </MemoryRouter></TooltipProvider></IntlProvider>
  </AdapterContext.Provider></QueryClientProvider>;
  const view = render(surface(true));
  try {
    expect(view.container.querySelector('[data-slot="run-output"]')?.getAttribute("data-state")).toBe("open");
    await userEvent.setup().click(screen.getByRole("button", { name: catalogs["en-US"].activity.output.hide }));
    view.rerender(surface(false));
    expect(view.container.querySelector('[data-slot="run-output"]')?.getAttribute("data-state")).toBe("closed");
  } finally { view.unmount(); client.clear(); f.helper.reset(); }
});

it.each(["known", "unknown"] as const)("a %s generic redeploy failure with a named unhealthy service collapses raw output only where the name is shown (K-1, A3)", (outcomeState) => {
  // Producer shape from the sandbox redeploy: generic runtime.failed next to the structured service failure.
  const detail = runtimeDetail(snapshot("0", { type: "project_redeploy", resourceType: "stack", resourceId: "example-project", status: "failed", outcomeState, step: "deploy", messageCode: "runtime.failed", error: sourceReason, latestMessage: sourceReason, endedAt: at,
    metadata: { deployServices: { v: 1, prepared: true, plan: true, services: [{ name: "app", check: true, image: "current", create: "done", start: "done", health: "error", failure: "unhealthy" }] } } } as Partial<ReturnType<typeof snapshot>>), {
    output: [{ timestamp: at, text: " Container example-app-1 Error ", stream: "stderr", level: "error", outputSeq: 1 }],
  });
  const run = renderRun(mapActivityDetail(detail), "en-US");
  const f = runtimeFixture();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(<QueryClientProvider client={client}><AdapterContext.Provider value={f.adapter}>
    <IntlProvider locale="en-US" messages={catalogs["en-US"]} timeZone="UTC"><TooltipProvider><MemoryRouter>
      <RunFocusBody run={run} now={Date.parse(at)} outputOpen />
      <RunOutput run={{ ...run, id: `${run.id}-console` }} defaultOpen fill />
    </MemoryRouter></TooltipProvider></IntlProvider>
  </AdapterContext.Provider></QueryClientProvider>);
  try {
    // An unconfirmed run hides the service projection, so no name is shown and the output stays open.
    expect(view.container.querySelector('[data-slot="dialog-error"]')?.textContent?.includes("app: Unhealthy")).toBe(outcomeState === "known");
    const [focus, console] = [...view.container.querySelectorAll('[data-slot="run-output"]')].map((output) => output.getAttribute("data-state"));
    expect([focus, console]).toEqual([outcomeState === "known" ? "closed" : "open", "open"]);
  } finally { view.unmount(); client.clear(); f.helper.reset(); }
});
