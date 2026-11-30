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
import { DEFAULT_CONTAINER_SORT, sortContainers } from "@/features/containers/container-filters";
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

const latest = (update: UpdateInfo): UpdateInfo => ({ state: "current", current: update.current, checkedAt: "2026-11-30T10:00:00Z", registry: "Docker Hub" });

/** Demo inventory where every stack service is current and only the standalone container listed last by default waits for an update. */
async function standaloneOnly(composePending: boolean) {
  const demo = createDemoAdapter();
  const [stacks, containers, hosts] = await Promise.all([demo.listStacks(), demo.listContainers(), demo.listHosts()]);
  const pendingUpdate = stacks.flatMap((s) => s.services).find((x) => hasUpdate(x.update))!.update;
  const target = sortContainers(containers.filter((c) => c.origin !== "compose"), new Map(hosts.map((h) => [h.id, h])), DEFAULT_CONTAINER_SORT).at(-1)!;
  const current: Stack[] = stacks.map((s) => ({ ...s, services: s.services.map((x) => ({ ...x, update: latest(x.update) })) }));
  const list: ContainerInfo[] = containers.map((c) => ({ ...c, update: c.id === target.id || (composePending && c.origin === "compose") ? pendingUpdate : latest(c.update) }));
  return { demo, stacks, current, list, target };
}

it("targets filtered stacks, else containers by update, else the plain stack list", async () => {
  // Compose containers carry updates too; their stack services already count them once.
  const { stacks, current, list } = await standaloneOnly(true);
  expect(list.filter((c) => c.origin === "compose" && hasUpdate(c.update)).length > 0).toBe(true);
  const inStacks = stacks.reduce((n, s) => n + s.services.filter((x) => hasUpdate(x.update)).length, 0);
  expect(updatesSummary(stacks, list)).toEqual({ count: inStacks + 1, href: "/stacks?status=updates" });
  // A standalone-only update must not open an empty stack list.
  expect(updatesSummary(current, list)).toEqual({ count: 1, href: "/containers?sort=update" });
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

it("opens the container list with the only pending update first", async () => {
  const { demo, current, list, target } = await standaloneOnly(false);
  preferencesStore.set((p) => ({ ...p, containersLayout: "table" }));
  const adapter = { ...demo, listStacks: async () => current, listContainers: async () => list };
  const { router } = renderRoutes([{ path: "/", element: <DashboardPage /> }, { path: "/containers", element: <ContainersPage /> }], ["/"], adapter);
  await userEvent.click(await screen.findByRole("link", { name: "1 Update" }, { timeout: 3000 }));
  await waitFor(() => expect(router.state.location.search).toBe("?sort=update"));
  const rows = await screen.findAllByRole("button", { name: /^Details zu .+ öffnen$/ });
  expect(rows[0]?.textContent).toBe(target.name);
});
