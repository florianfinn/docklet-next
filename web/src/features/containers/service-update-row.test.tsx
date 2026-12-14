// Source: docklet-next/issues/862
// Revision: 78315acc672284129f3643baace9c5de085feb60
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 test: the Containers list and inspector mark a stack service check as such.

import { screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { simulationStore } from "@/data/demo/simulation";
import type { ContainerInfo } from "@/domain/model";
import { renderRoutes } from "@/test/render";

import ContainersPage from "./ContainersPage";

beforeEach(() => simulationStore.set((s) => ({ ...s, latency: "instant", live: false })));
afterEach(() => { simulationStore.reset(); localStorage.clear(); });

it("shows the joined stack service state on the row and in the inspector, marked as the stack's check", async () => {
  const adapter = createDemoAdapter();
  const all = await adapter.listContainers();
  const base = all.find((c) => c.origin === "compose" && c.stackId)!;
  const latest = { ...base.image, tag: "9.9.9", version: "9.9.9" };
  const joined: ContainerInfo = { ...base, update: { state: "unchecked", current: base.image }, serviceUpdate: { state: "version", current: base.image, latest, level: "major", checkedAt: "2026-10-26T00:00:00Z", registry: "docker.io" } };
  adapter.listContainers = async () => all.map((c) => (c.id === base.id ? joined : c));
  renderRoutes([{ path: "/containers", element: <ContainersPage /> }], [`/containers?c=${encodeURIComponent(base.id)}`], adapter);
  const sheet = await screen.findByRole("dialog", { name: base.name });
  await waitFor(() => expect(within(sheet).queryByText(/hat den Service/)).not.toBeNull());
  const marks = document.querySelectorAll('[data-slot="update-via-stack"]');
  expect(marks.length).toBe(2);
  expect([...marks].map((mark) => mark.textContent?.includes("9.9.9"))).toEqual([true, true]);
  expect(screen.getAllByText("Stack-Prüfung").length).toBe(1);
});
