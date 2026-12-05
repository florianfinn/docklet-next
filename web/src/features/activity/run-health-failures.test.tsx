// Source: docklet-next/issues/764
// Revision: 99e6556a0396a3d3a1603304a609c2d3e82c6371
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original live admin probe and assigned-user isolation tests.

import { QueryClient, QueryClientProvider, useQueryClient } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import { IntlProvider } from "use-intl";
import { catalogs } from "@/app/i18n/catalog";
import { AdapterContext } from "@/data/use-adapter";
import { envelope, response, RUN_ID, runtimeDetail, runtimeFixture, snapshot } from "@/data/http/runtime-commands.test-support";
import type { CodedActionRun } from "@/data/message-code";
import * as dialogCommand from "@/shared/components/use-dialog-command";
import { TooltipProvider } from "@/shared/ui/tooltip";
import { ActionDialog } from "./ActionDialog";
import { queryKeys } from "@/data/query-keys";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import * as principal from "@/data/use-principal";
import { activity, type Activity } from "@/data/http/activity-reader.test-support";
import { mapActivitySummary } from "@/data/http/map-dto";
import { renderRun } from "@/data/message-code";
import { renderWithApp } from "@/test/render";
import { RunErrorBox } from "./RunFocus";
import { safeProbeOutput } from "./probe-output";
import { actionDialogStore, openActionDialog } from "./action-dialog-store";
import { activityStore } from "./activity-store";

const mask = "•••";

afterEach(() => { vi.restoreAllMocks(); setAppLocale("de"); });

it.each([false, true])("names the failure for assigned user=%s; only admins read probes", async (user) => {
 setAppLocale("en-US");
 vi.spyOn(principal, "useIsUser").mockReturnValue(user);
 const demo = createDemoAdapter();
 const stack = await demo.getStack("media");
 stack.services = [{ ...stack.services[0]!, name: "web / app", containerId: "live-container" }];
 const health = vi.fn(async (id: string) => ({ containerId: id, running: true, status: "unhealthy" as const, failingStreak: 1, probes: [
  { start: "2026-12-01T10:00:00Z", exitCode: 9, output: "old failure" },
  { start: "2026-12-01T10:01:00Z", exitCode: 7, output: "https://name:secret@example.com token=example password=example\nAuthorization: Bearer secret\n" + "x".repeat(400) },
  { start: "2026-12-01T10:02:00Z", exitCode: 0, output: "success" },
 ] }));
 const run = { ...renderRun(mapActivitySummary({ ...activity("good"), status: "failed", step: "deploy", metadata: { deployServices: { v: 1, services: [{ name: "web / app", failure: "unhealthy" }] } } }), "en-US"), stackId: "stack / id" };
 const getStack = vi.fn(async () => stack);
 function Refresh() {
  const client = useQueryClient();
  return <button onClick={() => void client.invalidateQueries({ queryKey: queryKeys.stack(run.stackId) })}>Refresh stack</button>;
 }
 const view = renderWithApp(<><RunErrorBox run={run} /><Refresh /></>, { ...demo, getStack, getContainerHealth: health });
 expect(screen.getByText("web / app: Unhealthy") !== null).toBe(true);
 if (user) {
  expect(screen.queryByRole("link", { name: "Show Health" }) === null).toBe(true);
  expect(health).not.toHaveBeenCalled(); expect(getStack).not.toHaveBeenCalled();
 } else {
  expect(screen.getByRole("link", { name: "Show Health" }).getAttribute("href")).toBe("/stacks/stack%20%2F%20id?tab=health&service=web%20%2F%20app");
  await waitFor(() => expect(view.container.querySelector('[data-slot="failure-probe"]') !== null).toBe(true));
  expect(health).toHaveBeenCalledWith("live-container");
  const line = view.container.querySelector('[data-slot="failure-probe"]')!.textContent!;
  expect(line.length).toBe(240); expect(line).toContain("Current container, latest failed probe: exit code 7:"); expect(line).toContain(`https://${mask}@example.com token=${mask} password=${mask} Authorization: ${mask}`);
  expect(line).not.toContain("secret"); expect(line).not.toContain("\n");
  getStack.mockResolvedValue({ ...stack, services: [{ ...stack.services[0]!, containerId: "replacement-container" }] });
  fireEvent.click(screen.getByRole("button", { name: "Refresh stack" }));
  await waitFor(() => expect(health).toHaveBeenCalledWith("replacement-container"));
  // Outside the action dialog the link only closes the activity centre.
  activityStore.set((s) => ({ ...s, open: true }));
  fireEvent.click(screen.getByRole("link", { name: "Show Health" }));
  expect(activityStore.get().open).toBe(false);
 }
 view.unmount();
});
it("redacts quoted values and mixed-case keys before truncation", () => {
 expect(safeProbeOutput('TOKEN="<two words>" password=example&ok=yes\nAUTHORIZATION: Basic abc\nhttps://user:pass@example.com/')).toBe(`TOKEN=${mask} password=${mask}&ok=yes AUTHORIZATION: ${mask} https://${mask}@example.com/`);
});
it("redacts bare bearer tokens, API key headers, key=value pairs, JSON and CLI passwords", () => {
 // Synthetic credential shapes; each flagged line carries an exact reviewed publication exception.
 const output = [
  'curl -H "X-Api-Key: example-key" -H \'Bearer example-bearer\'',
  "?api_key=example-q&secret=example-s",
  '{"password":"example-j\\"tail"}',
  "PASSWORD: example-p --password example-f -p 8080",
 ].join(" ");
 const safe = safeProbeOutput(output);
 for (const value of ["example-key", "example-bearer", "example-q", "example-s", "example-j", "tail", "example-p", "example-f"]) expect(safe).not.toContain(value);
 expect(safeProbeOutput("--password example-start")).not.toContain("example-start");
 // Shell single quotes are literal: a trailing backslash does not escape the closing quote.
 expect(safeProbeOutput("--password 'example one\\' rest")).toBe("--password ••• rest");
 expect(safe).toContain("-p 8080");
 expect(safe).toContain("curl -H");
});
it("says more services may have failed only when failing rows fill the truncated list", () => {
 setAppLocale("en-US");
 const failing = Array.from({ length: 64 }, (_, i) => ({ name: `svc-${String(i).padStart(2, "0")}`, failure: "timeout" }));
 const render = (services: unknown[]) => renderWithApp(<RunErrorBox run={renderRun(mapActivitySummary({ ...activity("good"), status: "failed", step: "deploy", metadata: { deployServices: { v: 1, truncated: true, services } } }), "en-US")} />, createDemoAdapter());
 const full = render(failing);
 expect(screen.getByText("More services may have failed; they are not shown.") !== null).toBe(true);
 full.unmount();
 render([...failing.slice(1), { name: "svc-healthy" }]);
 expect(screen.queryByText("More services may have failed; they are not shown.") === null).toBe(true);
});
it("names a one-shot timeout as not completed for every reader", () => {
 setAppLocale("en-US");
 const run = renderRun(mapActivitySummary({ ...activity("good"), status: "failed", step: "deploy", metadata: { deployServices: { v: 1, services: [{ name: "migrate", failure: "timeout", oneShot: true }, { name: "app", failure: "timeout" }] } } }), "en-US");
 renderWithApp(<RunErrorBox run={run} />, createDemoAdapter());
 expect(screen.getByText("migrate: Not completed in time") !== null).toBe(true);
 expect(screen.getByText("app: Not healthy in time") !== null).toBe(true);
});
it("the Health link in the action dialog uses the dialog's own close, command feedback included", async () => {
 vi.spyOn(principal, "useIsUser").mockReturnValue(false);
 const original = dialogCommand.useDialogCommand, dismiss = vi.fn();
 vi.spyOn(dialogCommand, "useDialogCommand").mockImplementation((...args) => {
  const feedback = original(...args);
  return { ...feedback, dismiss: () => { dismiss(); feedback.dismiss(); } };
 });
 const f = runtimeFixture();
 f.state.run = snapshot("0", { status: "failed", type: "project_deploy", resourceType: "stack", resourceId: "example-project", step: "deploy", metadata: { deployServices: { v: 1, services: [{ name: "app", failure: "unhealthy" }] } } } as Partial<ReturnType<typeof snapshot>>);
 f.state.read = () => envelope(runtimeDetail(f.state.run));
 f.state.activity = (url: URL) => url.pathname.endsWith("/activities") ? response({ success: true, data: [f.state.run], pagination: { totalItems: 1 } }) : envelope(runtimeDetail(f.state.run));
 const coded = mapActivitySummary(f.state.run as Activity);
 const adapter = { ...f.adapter, listActions: async () => [coded], subscribeActions: (push: (runs: CodedActionRun[]) => void) => { push([coded]); return () => {}; } };
 openActionDialog(RUN_ID); activityStore.set((s) => ({ ...s, open: true }));
 const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
 const view = render(<QueryClientProvider client={client}><AdapterContext.Provider value={adapter}>
  <IntlProvider locale="en-US" messages={catalogs["en-US"]} timeZone="UTC"><TooltipProvider><MemoryRouter><ActionDialog /></MemoryRouter></TooltipProvider></IntlProvider>
 </AdapterContext.Provider></QueryClientProvider>);
 try {
  const link = await screen.findByRole("link", { name: "Show Health" });
  fireEvent.click(link);
  expect(dismiss).toHaveBeenCalled();
  expect(actionDialogStore.get().runId === undefined).toBe(true); expect(activityStore.get().open).toBe(false);
 } finally { view.unmount(); client.clear(); actionDialogStore.reset(); f.helper.reset(); }
});
