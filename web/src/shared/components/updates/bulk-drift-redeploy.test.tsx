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
import type { Stack } from "@/domain/model";
import { ImageDriftController } from "./image-drift";
import { clearSentStackRequests, imageDriftIntents, partitionDriftedRedeploy, requestImageDriftConfirmation } from "./image-drift-request";

afterEach(() => { cleanup(); clearSentStackRequests(); imageDriftIntents.clear(); setAppLocale("de"); });

const drifted = (stack: Stack, id: string, ref: string): Stack => ({ ...stack, id, name: id, services: stack.services.slice(0, 1).map((service) => ({ ...service, update: { state: "unchecked" as const, current: service.image, runningImageRefs: [ref], definitionImage: "example.com/definition:1" } })) });

it("bulk redeploy confirms each drifted stack in turn and batches only the rest", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const base = await adapter.getStack("media");
  const one = drifted(base, "drift-one", "example.com/external:2"), two = drifted(base, "drift-two", "example.com/external:3");
  const plain = { ...base, id: "plain", services: base.services.slice(0, 1).map((service) => ({ ...service, update: { state: "unchecked" as const, current: service.image } })) };
  const items = [{ id: one.id }, { id: plain.id }, { id: two.id }];
  const { run, drifted: confirm } = partitionDriftedRedeploy(items, [one, plain, two]);
  expect(run).toEqual([{ id: "plain" }]);
  expect(confirm.map((stack) => stack.id)).toEqual(["drift-one", "drift-two"]);

  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  renderWithApp(<ImageDriftController />, adapter);
  for (const stack of confirm) requestImageDriftConfirmation({ stack, command: "redeploy" });
  expect((await screen.findByRole("alertdialog")).textContent).toContain("example.com/external:2");
  fireEvent.click(screen.getByRole("button", { name: "Deploy with definition images" }));
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith("drift-one", "redeploy", { imageDriftAccepted: [{ service: one.services[0]!.name, runningImageRefs: ["example.com/external:2"] }] }));
  await waitFor(() => expect(screen.getByRole("alertdialog").textContent).toContain("example.com/external:3"));
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(deploy).toHaveBeenCalledTimes(1);
});
