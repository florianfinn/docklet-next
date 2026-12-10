// Source: docklet-next/issues/820
// Revision: 9b5f7b54c2486fa7bc53ff044a63ed833a244da7
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original regression for bulk redeploy of drifted stacks (M57 candidate cell B1).

import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { setAppLocale } from "@/app/i18n/locale-store";
import { renderWithApp } from "@/test/render";
import { act } from "@testing-library/react";
import { registerIdentityLifetime } from "@/data/identity-lifetime";
import type { Stack } from "@/domain/model";
import { ImageDriftController } from "./image-drift";
import { clearSentStackRequests, imageDriftIntents, partitionDriftedDeploy, requestImageDriftConfirmation } from "./image-drift-request";
import { confirmDriftedBulk } from "./bulk-drift";

afterEach(() => { cleanup(); clearSentStackRequests(); imageDriftIntents.clear(); setAppLocale("de"); });

const drifted = (stack: Stack, id: string, ref: string): Stack => ({ ...stack, id, name: id, services: stack.services.slice(0, 1).map((service) => ({ ...service, update: { state: "unchecked" as const, current: service.image, runningImageRefs: [ref], definitionImage: "example.com/definition:1" } })) });

it("bulk redeploy confirms each drifted stack in turn and batches only the rest", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const base = await adapter.getStack("media");
  const one = drifted(base, "drift-one", "example.com/external:2"), two = drifted(base, "drift-two", "example.com/external:3");
  const plain = { ...base, id: "plain", services: base.services.slice(0, 1).map((service) => ({ ...service, update: { state: "unchecked" as const, current: service.image } })) };
  const items = [{ id: one.id }, { id: plain.id }, { id: two.id }];
  const { run, drifted: confirm } = partitionDriftedDeploy("redeploy", items, [one, plain, two]);
  expect(run).toEqual([{ id: "plain" }]);
  expect(confirm.map((stack) => stack.id)).toEqual(["drift-one", "drift-two"]);
  // Start is a deploy-type command too; stop, restart and update keep their batch.
  expect(partitionDriftedDeploy("start", items, [one, plain, two]).drifted.map((stack) => stack.id)).toEqual(["drift-one", "drift-two"]);
  for (const action of ["stop", "restart", "update"]) expect(partitionDriftedDeploy(action, items, [one, plain, two])).toEqual({ run: items, drifted: [] });

  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  renderWithApp(<ImageDriftController />, adapter);
  const accepted = vi.fn(), cancelled = vi.fn();
  for (const stack of confirm) requestImageDriftConfirmation({ stack, command: "redeploy", ...(stack.id === "drift-two" ? { onAccepted: accepted, onCancelled: cancelled } : {}) });
  expect((await screen.findByRole("alertdialog")).textContent).toContain("example.com/external:2");
  fireEvent.click(screen.getByRole("button", { name: "Deploy with definition images" }));
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith("drift-one", "redeploy", { imageDriftAccepted: [{ service: one.services[0]!.name, runningImageRefs: ["example.com/external:2"] }] }));
  await waitFor(() => expect(screen.getByRole("alertdialog").textContent).toContain("example.com/external:3"));
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(deploy).toHaveBeenCalledTimes(1);
  expect(accepted).not.toHaveBeenCalled();
  expect(cancelled).toHaveBeenCalledTimes(1);
});

it("a bulk owner receives the consent of a confirmed start and nothing from the controller itself", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const stack = drifted(await adapter.getStack("media"), "drift-start", "example.com/external:4");
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  const accepted = vi.fn(), cancelled = vi.fn();
  renderWithApp(<ImageDriftController />, adapter);
  requestImageDriftConfirmation({ stack, command: "start", onAccepted: accepted, onCancelled: cancelled });
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getByRole("button", { name: "Deploy with definition images" }));
  await waitFor(() => expect(accepted).toHaveBeenCalledExactlyOnceWith({ imageDriftAccepted: [{ service: stack.services[0]!.name, runningImageRefs: ["example.com/external:4"] }] }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(cancelled).not.toHaveBeenCalled();
  expect(deploy).not.toHaveBeenCalled();
});

it("a confirmed drifted stack is admitted before the next confirmation is decided; one result covers all", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const base = await adapter.getStack("media");
  const one = drifted(base, "drift-one", "example.com/external:2"), two = drifted(base, "drift-two", "example.com/external:3");
  vi.spyOn(adapter, "getCapability").mockImplementation(async (operationId, resourceRef) => ({ operationId, resourceRef: resourceRef!, available: true }));
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run-one");
  renderWithApp(<ImageDriftController />, adapter);
  const items = [one, two].map((stack) => ({ id: stack.id, name: stack.name, host: "Example host", kind: "stack" as const }));
  const done = confirmDriftedBulk(adapter, "redeploy", [one, two], items);
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getByRole("button", { name: "Deploy with definition images" }));
  await waitFor(() => expect(screen.getByRole("alertdialog").textContent).toContain("example.com/external:3"));
  // The first stack runs now, while the second confirmation is still open.
  expect(deploy).toHaveBeenCalledExactlyOnceWith("drift-one", "redeploy", { imageDriftAccepted: [{ service: one.services[0]!.name, runningImageRefs: ["example.com/external:2"] }] });
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  const results = await done;
  expect(results!.map((row) => [row.id, row.outcome, row.code])).toEqual([["drift-one", "started", undefined], ["drift-two", "skipped", "compose.image-drift"]]);
  expect(deploy).toHaveBeenCalledTimes(1);
});

it("an identity change during the last pending admission publishes no result for the old identity", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  let version = 0, reset = () => {};
  registerIdentityLifetime(adapter.subscribeChanges, { version: () => version, active: () => true, listen: (cb) => { reset = cb; return () => {}; } });
  const stack = drifted(await adapter.getStack("media"), "drift-held", "example.com/external:5");
  vi.spyOn(adapter, "getCapability").mockImplementation(async (operationId, resourceRef) => ({ operationId, resourceRef: resourceRef!, available: true }));
  let settle!: (id: string) => void;
  vi.spyOn(adapter, "runStackCommand").mockReturnValue(new Promise<string>((resolve) => { settle = resolve; }));
  renderWithApp(<ImageDriftController />, adapter);
  const done = confirmDriftedBulk(adapter, "redeploy", [stack], [{ id: stack.id, name: stack.name, host: "Example host", kind: "stack" }]);
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getByRole("button", { name: "Deploy with definition images" }));
  await waitFor(() => expect(adapter.runStackCommand).toHaveBeenCalledTimes(1));
  act(() => { version = 1; reset(); });
  settle("late-run");
  expect(await done).toBeUndefined();
});

it.each(["cancel", "confirm"])("replacing a real bulk request settles both owners exactly once (%s)", async action => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const stack = drifted(await adapter.getStack("media"), "shared", "example.com/app:2");
  vi.spyOn(adapter, "getCapability").mockImplementation(async (operationId, resourceRef) => ({operationId, resourceRef: resourceRef!, available: true}));
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("sent");
  renderWithApp(<ImageDriftController/>, adapter);
  const items = [{id: stack.id, name: stack.name, host: "Example", kind: "stack" as const}];
  const first = confirmDriftedBulk(adapter, "start", [stack], items);
  const second = confirmDriftedBulk(adapter, "redeploy", [stack], items);
  expect((await first)?.map(row => [row.id, row.outcome])).toEqual([[stack.id, "skipped"]]);
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getByRole("button", {name: action === "cancel" ? "Cancel" : "Deploy with definition images"}));
  expect((await second)?.map(row => [row.id, row.outcome])).toEqual([[stack.id, action === "confirm" ? "started" : "skipped"]]);
  await waitFor(() => expect(screen.queryByRole("alertdialog") === null).toBe(true));
  expect(deploy).toHaveBeenCalledTimes(action === "confirm" ? 1 : 0);
});
