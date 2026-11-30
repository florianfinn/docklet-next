// Source: docklet-next/pull/733
// Revision: b48fcc9631f01351c34bbb3270dafb1bdd668cb9
// Retrieved: 2026-11-30
// License: Apache-2.0
// Deviations: Original proofs that the dashboard updates chip opens the list holding the counted updates.

import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { simulationStore } from "@/data/demo/simulation";
import type { ContainerInfo, Stack, UpdateInfo } from "@/domain/model";
import { hasUpdate, summarizeUpdates } from "@/domain/updates";
import ContainersPage from "@/features/containers/ContainersPage";
import StacksPage from "@/features/stacks/overview/StacksPage";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { renderRoutes } from "@/test/render";

import { updatesSummary } from "./attention";
import DashboardPage from "./DashboardPage";

beforeEach(() => simulationStore.set((s) => ({ ...s, latency: "instant", live: false })));
afterEach(() => {
  preferencesStore.reset();
  simulationStore.reset();
  localStorage.clear();
});

it("targets filtered stacks, else containers by update, else the plain stack list", async () => {
  const demo = createDemoAdapter();
  const [stacks, containers] = await Promise.all([demo.listStacks(), demo.listContainers()]);
  const latest = (update: UpdateInfo): UpdateInfo => ({ state: "current", current: update.current, checkedAt: "2026-11-30T10:00:00Z", registry: "Docker Hub" });
  const current: Stack[] = stacks.map((s) => ({ ...s, services: s.services.map((x) => ({ ...x, update: latest(x.update) })) }));
  const pendingUpdate = stacks.flatMap((s) => s.services).find((x) => hasUpdate(x.update))!.update;
  // Exactly one standalone container waits for an update; every stack service is current.
  const pending: ContainerInfo[] = containers.filter((c) => c.origin !== "compose").map((c, i) => ({ ...c, update: i === 0 ? pendingUpdate : latest(c.update) }));
  expect(updatesSummary(stacks, []).href).toBe("/stacks?status=updates");
  // A standalone-only update must not open an empty stack list.
  expect(updatesSummary(current, pending)).toEqual({ count: 1, href: "/containers?sort=update" });
  expect(updatesSummary(current, []).href).toBe("/stacks");
});

it("opens the stack list showing only stacks with pending updates", async () => {
  const demo = createDemoAdapter();
  const stacks = await demo.listStacks();
  const withUpdates = stacks.filter((s) => summarizeUpdates(s.services).pending > 0).map((s) => s.name);
  const without = stacks.filter((s) => summarizeUpdates(s.services).pending === 0).map((s) => s.name);
  expect([withUpdates.length > 0, without.length > 0]).toEqual([true, true]);
  preferencesStore.set((p) => ({ ...p, stacksLayout: "table" }));
  renderRoutes([{ path: "/", element: <DashboardPage /> }, { path: "/stacks", element: <StacksPage /> }], ["/"], demo);
  const summary = await screen.findByRole("link", { name: /^\d+ Updates?$/ }, { timeout: 3000 });
  await userEvent.click(summary);
  await screen.findByRole("link", { name: `Stack ${withUpdates[0]} öffnen` });
  const names = screen.getAllByRole("link", { name: /^Stack .+ öffnen$/ }).map((a) => a.textContent);
  expect(names.toSorted()).toEqual(withUpdates.toSorted());
});

it("opens the container list with pending updates first", async () => {
  preferencesStore.set((p) => ({ ...p, containersLayout: "table" }));
  renderRoutes([{ path: "/containers", element: <ContainersPage /> }], ["/containers?sort=update"]);
  const head = await screen.findByRole("button", { name: "Nach Update sortieren" });
  await waitFor(() => expect(head.closest("th")?.getAttribute("aria-sort")).toBe("descending"));
});
