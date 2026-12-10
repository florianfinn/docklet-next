// Source: docklet-next/issues/825
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original StacksPage bulk start/redeploy gesture and combined-summary regression tests.

import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { simulationStore } from "@/data/demo/simulation";
import { setAppLocale } from "@/app/i18n/locale-store";
import { renderWithApp } from "@/test/render";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { ImageDriftController } from "@/shared/components/updates/image-drift";
import { BulkResultController } from "@/shared/components/bulk-result-dialog";
import { bulkResultStore } from "@/shared/components/bulk-result-store";
import StacksPage from "./StacksPage";

const notify = vi.hoisted(() => vi.fn());
vi.mock("sonner", async load => { const actual = await load<typeof import("sonner")>(); return {...actual, toast: Object.assign(notify, {success: vi.fn(), error: vi.fn(), warning: vi.fn()})}; });
afterEach(() => { cleanup(); preferencesStore.reset(); simulationStore.reset(); bulkResultStore.reset(); setAppLocale("de"); notify.mockReset(); vi.restoreAllMocks(); });

it.each(["redeploy", "start"] as const)("StacksPage bulk %s admits plain and confirmed stacks immediately, cancels the second and publishes one summary", async command => {
  setAppLocale("en-US");
  preferencesStore.set(p => ({...p, stacksMode: "advanced", stacksLayout: "table"}));
  simulationStore.set(s => ({...s, latency: "instant", live: false}));
  const adapter = createDemoAdapter(), base = await adapter.getStack("media");
  const stacks = ["drift-one", "drift-two", "plain"].map((id, i) => ({...base, id, name: id, services: base.services.slice(0, 1).map(service => ({...service, update: {state: "unchecked" as const, current: service.image, ...(i < 2 ? {runningImageRefs: [`example.com/app:${i+2}`], definitionImage: "example.com/app:1"} : {})}}))}));
  vi.spyOn(adapter, "listStacks").mockResolvedValue(stacks);
  vi.spyOn(adapter, "getCapability").mockImplementation(async (operationId, resourceRef) => ({operationId, resourceRef: resourceRef!, available: true}));
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("sent");
  renderWithApp(<><StacksPage/><ImageDriftController/><BulkResultController/></>, adapter);
  for (const stack of stacks) await userEvent.click(await screen.findByRole("checkbox", {name: `Select ${stack.name}`}));
  const toolbar = screen.getByRole("toolbar", {name: "3 stacks selected"});
  const button = within(toolbar).getByRole("button", {name: command === "start" ? "Start" : "Redeploy"});
  await waitFor(() => expect(button.hasAttribute("disabled")).toBe(false));
  await userEvent.click(button);
  await waitFor(() => expect(deploy.mock.calls.length).toBeGreaterThan(0));
  expect(deploy).toHaveBeenCalledExactlyOnceWith("plain", command, undefined);
  await screen.findByRole("alertdialog");
  await userEvent.click(screen.getByRole("button", {name: "Deploy with definition images"}));
  await waitFor(() => expect(screen.getByRole("alertdialog").textContent).toContain("example.com/app:3"));
  expect(deploy).toHaveBeenCalledTimes(2);
  expect(deploy.mock.calls[1]).toEqual(["drift-one", command, {imageDriftAccepted: [{service: stacks[0]!.services[0]!.name, runningImageRefs: ["example.com/app:2"]}]}]);
  expect(notify).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", {name: "Cancel"}));
  await waitFor(() => expect(notify).toHaveBeenCalledTimes(1));
  act(() => notify.mock.calls[0]![1].action.onClick());
  await screen.findByRole("dialog");
  expect(bulkResultStore.get().results.map(row => [row.id, row.outcome])).toEqual([["plain", "started"], ["drift-one", "started"], ["drift-two", "skipped"]]);
  expect(screen.getByRole("dialog").textContent).toContain("drift-two");
  expect(screen.getByRole("dialog").textContent).toContain("Skipped");
  expect(deploy).toHaveBeenCalledTimes(2);
});
