// Source: docklet-next/issues/817
// Revision: c39877be55dd2f7c4a0987ee15f6a3fbf13a8b6b
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original rebuild action gestures and guard coverage.

import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { act } from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { CodedActionRun } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderWithApp } from "@/test/render";
import { setAppLocale } from "@/app/i18n/locale-store";
import { RebuildDeployButton, RebuildDeployController } from "./rebuild-deploy";
import { ImageDriftController } from "./image-drift";
import type { Stack } from "@/domain/model";
import { mapStack } from "@/data/http/inventory-mapping";
import { clearSentStackRequests, imageDriftIntents, rememberStackRequest } from "./image-drift-request";

const label = "Rebuild and deploy";
let cacheRuns: (runs: CodedActionRun[]) => void = () => {};
afterEach(() => { cleanup(); clearSentStackRequests(); imageDriftIntents.clear(); setAppLocale("de"); });
async function setup(patch: Partial<Stack> = {}, denied = false) {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const stack = { ...await adapter.getStack("media"), hasBuildDirective: true, ...patch };
  vi.spyOn(adapter, "getStack").mockResolvedValue(stack);
  if (denied) {
    const getCapability = adapter.getCapability.bind(adapter);
    vi.spyOn(adapter, "getCapability").mockImplementation(async (operationId, resourceRef) => ({ ...await getCapability(operationId, resourceRef), ...(operationId === "redeployStack" ? { available: false, disabledReasonCode: "capability.unavailable" } : {}) }));
  }
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  let publish: (runs: CodedActionRun[]) => void = () => {};
  vi.spyOn(adapter, "subscribeActions").mockImplementation(listener => { publish = listener; listener([]); return () => {}; });
  const active = { id: "active", kind: "redeploy", title: { code: "x", params: {}, sourceText: "Deploy" }, target: { code: "x", params: {}, sourceText: "app" }, hostId: "0", stackId: stack.id, services: [], steps: [], status: "running", progress: 0, startedAt: "2026-12-08T00:00:00Z", log: [], output: [] } as unknown as CodedActionRun;
  function Harness() {
    const client = useQueryClient();
    cacheRuns = runs => client.setQueryData(["actions"], runs);
    return <><RebuildDeployButton stack={stack} /><RebuildDeployController /><ImageDriftController />
      <button onClick={() => publish([active])}>Lock run</button></>;
  }
  renderWithApp(<Harness />, adapter);
  return { adapter, stack, deploy, publish: (runs: CodedActionRun[]) => publish(runs) };
}
it("maps only the producer's explicit stack build flag", () => {
  const row = { id: "sample", name: "sample", status: "stopped", hasBuildDirective: true, createdAt: "2026-12-08T00:00:00Z", updatedAt: "2026-12-08T00:00:00Z", isArchived: false, path: "/stacks/sample", runningCount: 0, serviceCount: 0, tags: [] };
  expect(mapStack(row, "0", [], { stale: false } as never).hasBuildDirective).toBe(true);
  expect(mapStack({ ...row, hasBuildDirective: false }, "0", [], { stale: false } as never).hasBuildDirective).toBe(false);
});
it("hides the action without build services", async () => {
  await setup({ hasBuildDirective: false });
  expect(screen.queryByRole("button", { name: label }) === null).toBe(true);
});
it("cancel sends nothing; confirmation sends exactly the build option", async () => {
  const { deploy } = await setup();
  fireEvent.click(await screen.findByRole("button", { name: label }));
  expect((await screen.findByRole("alertdialog")).textContent).toContain("All build services");
  await screen.findByText("A restore point is kept.");
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(deploy).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: label }));
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getAllByRole("button", { name: label }).at(-1)!);
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith("media", "redeploy", { pullPolicy: "build" }));
});
it("runs the drift confirmation before rebuild and forwards its acceptance", async () => {
  const original = await createDemoAdapter().getStack("media");
  const services = original.services.slice(0, 1).map(s => ({ ...s, update: { state: "unchecked" as const, current: s.image, runningImageRefs: ["example.com/external:2"], definitionImage: "example.com/definition:1" } }));
  const { deploy } = await setup({ services });
  fireEvent.click(await screen.findByRole("button", { name: label }));
  expect((await screen.findByRole("alertdialog")).textContent).toContain("Runs a different image");
  expect(screen.queryByText("All build services will be rebuilt.") === null).toBe(true);
  expect(deploy).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Deploy with definition images" }));
  await screen.findByText("All build services will be rebuilt.");
  expect(deploy).not.toHaveBeenCalled();
  fireEvent.click(screen.getAllByRole("button", { name: label }).at(-1)!);
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith("media", "redeploy", { pullPolicy: "build", imageDriftAccepted: [{ service: services[0]!.name, runningImageRefs: ["example.com/external:2"] }] }));
});
it.each([{ busyActionId: "busy" }, { inventory: { stale: true } }])("disables a locked or stale stack: %j", async patch => {
  await setup(patch as Partial<Stack>);
  await waitFor(() => expect((screen.getByRole("button", { name: label }) as HTMLButtonElement).disabled).toBe(true));
});
it("disables the action and an already open confirmation during a run lock", async () => {
  const { deploy } = await setup();
  fireEvent.click(await screen.findByRole("button", { name: label }));
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getByRole("button", { name: "Lock run", hidden: true }));
  await waitFor(() => expect(screen.getAllByRole("button", { name: label }).every(button => (button as HTMLButtonElement).disabled)).toBe(true));
  fireEvent.click(screen.getAllByRole("button", { name: label }).at(-1)!);
  expect(deploy).not.toHaveBeenCalled();
});
it.each(["en-US", "de"] as const)("%s shows why no restore point is available", async locale => {
  const { adapter } = await setup();
  setAppLocale(locale);
  vi.spyOn(adapter, "getUpdateBaseline").mockResolvedValue({ targetIdentity: "media", savedRevision: "a".repeat(64), observedRevision: "a".repeat(64), autoExcluded: false, available: false, code: "update.config-drift" });
  const action = locale === "de" ? "Neu bauen und bereitstellen" : label;
  fireEvent.click(await screen.findByRole("button", { name: action }));
  await waitFor(() => expect(screen.getByRole("status").textContent).toContain(locale === "de" ? "gespeicherten Stack-Änderungen" : "saved stack changes"));
  expect(screen.getByRole("status").textContent).toContain(locale === "de" ? "möglicherweise nicht erhalten" : "may not be retained");
});

it("uses the redeploy capability for the rebuild action", async () => {
  const { deploy } = await setup({}, true);
  await waitFor(() => expect((screen.getByRole("button", { name: label }) as HTMLButtonElement).disabled).toBe(true));
  fireEvent.click(screen.getByRole("button", { name: label }));
  expect(screen.queryByRole("alertdialog") === null).toBe(true);
  expect(deploy).not.toHaveBeenCalled();
});

// A rebuild refused by drift that appeared after the read is confirmed as a rebuild again,
// not as the last other command this browser sent for the stack.
it("re-confirms a drift-refused rebuild as a rebuild", async () => {
  const { adapter, deploy } = await setup();
  rememberStackRequest("media", "start", { pullPolicy: "never" });
  fireEvent.click(await screen.findByRole("button", { name: label }));
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getAllByRole("button", { name: label }).at(-1)!);
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith("media", "redeploy", { pullPolicy: "build" }));
  const original = await createDemoAdapter().getStack("media");
  const services = original.services.slice(0, 1).map(s => ({ ...s, update: { state: "unchecked" as const, current: s.image, runningImageRefs: ["example.com/external:2"], definitionImage: "example.com/definition:1" } }));
  vi.spyOn(adapter, "getStack").mockResolvedValue({ ...original, hasBuildDirective: true, services });
  const run = { id: "run", kind: "redeploy", title: { code: "x", params: {}, sourceText: "Deploy" }, target: { code: "x", params: {}, sourceText: "app" }, hostId: "0", stackId: "media", services: [], steps: [], progress: 0, startedAt: "2026-12-08T00:00:00Z", log: [], output: [] };
  act(() => cacheRuns([{ ...run, status: "running" } as unknown as CodedActionRun]));
  act(() => cacheRuns([{ ...run, status: "failed", lifecycleCode: "compose.image-drift" } as unknown as CodedActionRun]));
  fireEvent.click(await screen.findByRole("button", { name: "Deploy with definition images" }));
  // The accepted drift reopens the rebuild confirmation with the acceptance; the stack's
  // last other request (Start, pullPolicy never) is never resent.
  await screen.findByText("All build services will be rebuilt.");
  expect(deploy.mock.calls.some(call => call[1] === "start")).toBe(false);
  expect(deploy).toHaveBeenCalledTimes(1);
});

it("names the build services from the stack detail read", async () => {
  await setup({ buildServices: ["api", "web"] });
  fireEvent.click(await screen.findByRole("button", { name: label }));
  expect((await screen.findByRole("alertdialog")).textContent).toContain("Rebuilt services: api, web.");
  const row = { id: "sample", name: "sample", status: "stopped", hasBuildDirective: true, buildServices: ["api"], createdAt: "2026-12-08T00:00:00Z", updatedAt: "2026-12-08T00:00:00Z", isArchived: false, path: "/stacks/sample", runningCount: 0, serviceCount: 0, tags: [] };
  expect(mapStack(row, "0", [], { stale: false } as never).buildServices).toEqual(["api"]);
});

it("shows a loading line, never a missing restore point, while the baseline status loads", async () => {
  const { adapter } = await setup();
  vi.spyOn(adapter, "getUpdateBaseline").mockReturnValue(new Promise(() => {}));
  fireEvent.click(await screen.findByRole("button", { name: label }));
  await screen.findByRole("alertdialog");
  await waitFor(() => expect(screen.getByRole("status").textContent).toBe("Loading update state…"));
  expect(screen.getByRole("status").textContent?.includes("No restore point")).toBe(false);
});
