// Source: docklet-next/issues/764
// Revision: 99e6556a0396a3d3a1603304a609c2d3e82c6371
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original live admin probe and assigned-user isolation tests.

import { useQueryClient } from "@tanstack/react-query";
import { queryKeys } from "@/data/query-keys";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import * as principal from "@/data/use-principal";
import { activity } from "@/data/http/activity-reader.test-support";
import { mapActivitySummary } from "@/data/http/map-dto";
import { renderRun } from "@/data/message-code";
import { renderWithApp } from "@/test/render";
import { RunErrorBox } from "./RunFocus";
import { safeProbeOutput } from "./RunHealthFailures";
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
  expect(line.length).toBe(240); expect(line).toContain("Exit code 7:"); expect(line).toContain(`https://${mask}@example.com token=${mask} password=${mask} Authorization: ${mask}`);
  expect(line).not.toContain("secret"); expect(line).not.toContain("\n");
  getStack.mockResolvedValue({ ...stack, services: [{ ...stack.services[0]!, containerId: "replacement-container" }] });
  fireEvent.click(screen.getByRole("button", { name: "Refresh stack" }));
  await waitFor(() => expect(health).toHaveBeenCalledWith("replacement-container"));
  openActionDialog(run.id); activityStore.set((s) => ({ ...s, open: true }));
  fireEvent.click(screen.getByRole("link", { name: "Show Health" }));
  expect(actionDialogStore.get().runId === undefined).toBe(true); expect(activityStore.get().open).toBe(false);
 }
 view.unmount();
});
it("redacts quoted values and mixed-case keys before truncation", () => {
 expect(safeProbeOutput('TOKEN="<two words>" password=example&ok=yes\nAUTHORIZATION: Basic abc\nhttps://user:pass@example.com/')).toBe(`TOKEN=${mask} password=${mask}&ok=yes AUTHORIZATION: ${mask} https://${mask}@example.com/`);
});
