// Source: docklet-next/issues/724
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original runtime-only stack regressions for Stacks → Updates (#724 item 1).

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { DockletAdapter } from "@/data/adapter";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { simulationStore } from "@/data/demo/simulation";
import type { Stack } from "@/domain/model";
import { hasUpdate, summarizeUpdates } from "@/domain/updates";
import { hiddenStore } from "@/shared/preferences/hidden-store";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { renderRoutes } from "@/test/render";

import { sortStacks } from "./stack-filters";
import StacksPage from "./StacksPage";

beforeEach(() => {
  simulationStore.set((s) => ({ ...s, latency: "instant", live: false }));
});

afterEach(() => {
  hiddenStore.reset();
  preferencesStore.reset();
  simulationStore.reset();
  localStorage.clear();
});

interface Fixture {
  adapter: DockletAdapter;
  read: ReturnType<typeof vi.fn>;
  template: Stack;
  otherHost: string;
}

/** The demo adapter plus a runtime-only read: one project on the template's host, a name
 * collision with a tracked stack there, and the same name on another host. */
async function fixture(read?: (hostId: string) => Promise<Stack[]>): Promise<Fixture> {
  const adapter = createDemoAdapter();
  const tracked = await adapter.listStacks();
  const template = tracked.find((s) => summarizeUpdates(s.services).pending > 0)!;
  // Another online host with tracked stacks of its own, so a scope change keeps the list rendered.
  const otherHost = (await adapter.listHosts()).find((h) => h.status === "online" && h.id !== template.hostId && tracked.some((s) => s.hostId === h.id))!.id;
  const runtime = (hostId: string, name: string): Stack => ({ ...template, id: `${hostId}~compose:${name}`, hostId, name, labels: [], runtimeOnly: true });
  const rows = [runtime(template.hostId, "edge-tools"), runtime(template.hostId, template.name.toUpperCase()), runtime(otherHost, template.name)];
  const spy = vi.fn(read ?? (async (hostId: string) => rows.filter((s) => s.hostId === hostId)));
  adapter.listRuntimeOnlyStacks = spy;
  return { adapter, read: spy, template, otherHost };
}

const badges = () => screen.queryAllByText("Nur zur Laufzeit");

describe("runtime-only stacks under Stacks → Updates", () => {
  it("reads nothing while another status filter is selected", async () => {
    const f = await fixture();
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks"], f.adapter);
    await screen.findByRole("link", { name: `Stack ${f.template.name} öffnen` });
    expect(f.read).not.toHaveBeenCalled();
    expect(badges().length).toBe(0);
  });

  it("joins the preselected Updates filter; tracked names win on the same host only, and leaving the filter drops the rows", async () => {
    const f = await fixture();
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    expect((await screen.findByText("edge-tools")) !== null).toBe(true);
    await waitFor(() => expect(badges().length).toBe(2));
    // The collision on the template's host is dropped; the same name on another host stays.
    expect(screen.queryByText(f.template.name.toUpperCase()) === null).toBe(true);
    expect(f.read.mock.calls.map((call) => call[0])).toContain(f.otherHost);
    await userEvent.click(within(screen.getByRole("radiogroup", { name: "Statusfilter" })).getByRole("radio", { name: "Alle" }));
    await waitFor(() => expect(badges().length).toBe(0));
    expect(screen.queryByText("edge-tools") === null).toBe(true);
  });

  it.each([["keeps", false], ["discards", true]] as const)("%s a late answer depending on whether its host is still in scope", async (_, leave) => {
    let release: (rows: Stack[]) => void = () => {};
    const late = new Promise<Stack[]>((resolve) => (release = resolve));
    // The table layout renders every row it is given; host blocks would hide other hosts anyway.
    preferencesStore.set((p) => ({ ...p, stacksLayout: "table" }));
    const f = await fixture(async () => []);
    f.read.mockImplementation((hostId: string) => (hostId === f.template.hostId ? late : Promise.resolve([])));
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    await waitFor(() => expect(f.read).toHaveBeenCalledWith(f.template.hostId, expect.anything()));
    if (leave) preferencesStore.set((p) => ({ ...p, hostSelection: [f.otherHost] }));
    // The scoped list stays rendered: the remaining hosts' tracked stacks with updates are shown.
    await waitFor(() => expect(screen.getAllByRole("link", { name: /^Stack .* öffnen$/ }).length > 0).toBe(true));
    // act flushes the answer and every render it causes before the assertion.
    await act(async () => { release([{ ...f.template, id: `${f.template.hostId}~compose:late`, name: "late-project", labels: [], runtimeOnly: true }]); await late; });
    if (!leave) expect((await screen.findByText("late-project")) !== null).toBe(true);
    else expect(screen.queryByText("late-project") === null).toBe(true);
  });

  it.each([["table", false], ["hosts", false], ["table", true]] as const)("shows runtime-only rows where no managed stack is in scope (%s layout, stale host %s)", async (layout, stale) => {
    preferencesStore.set((p) => ({ ...p, stacksLayout: layout }));
    const f = await fixture();
    f.adapter.listStacks = async () => [];
    if (stale) {
      const listHosts = f.adapter.listHosts.bind(f.adapter);
      f.adapter.listHosts = async (...args) => (await listHosts(...args)).map((h) => (h.id === f.template.hostId ? { ...h, inventory: { ...h.inventory, stale: true } } : h));
    }
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    await waitFor(() => expect(f.read).toHaveBeenCalledWith(f.template.hostId, expect.anything()));
    await waitFor(() => expect(screen.queryByText("edge-tools") !== null).toBe(true));
    expect(screen.queryByText("Noch keine Stacks") === null).toBe(true);
  });

  it("compares effective Compose names and admits rows by the project's update summary", async () => {
    const f = await fixture();
    const tracked = await f.adapter.listStacks();
    // The tracked stack shows its display name but runs as Compose project "beta_stack".
    f.adapter.listStacks = async () => tracked.map((s) => (s.id === f.template.id ? { ...s, composeName: "beta_stack" } : s));
    const quiet = tracked.find((s) => summarizeUpdates(s.services).pending === 0)!;
    const runtime = (name: string, services = f.template.services): Stack => ({ ...f.template, id: `${f.template.hostId}~compose:${name}`, name, services, labels: [], runtimeOnly: true });
    f.read.mockImplementation(async (hostId: string) => (hostId === f.template.hostId ? [runtime(f.template.name), runtime("beta_stack"), { ...runtime("unproven", quiet.services), projectPending: 1 }] : []));
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    await waitFor(() => expect(f.read).toHaveBeenCalled());
    // Same display name, different Compose project: shown. Same Compose project: the tracked stack wins.
    await waitFor(() => expect(badges().length).toBe(2));
    expect(screen.queryByText("unproven") !== null).toBe(true);
    // The chip shows the hub's project-level update even where no service envelope attributes it (C-2).
    const chip = screen.getByRole("button", { name: "Update-Status für unproven: 1 Update. Eingabetaste öffnet Details." });
    expect(chip.textContent?.includes("1 Update")).toBe(true);
    expect(screen.queryByText("beta_stack") === null).toBe(true);
  });

  it("aborts a running read when the filter is left", async () => {
    const signals: AbortSignal[] = [];
    const f = await fixture();
    f.read.mockImplementation((_hostId: string, signal?: AbortSignal) => { if (signal) signals.push(signal); return new Promise<Stack[]>(() => {}); });
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    await waitFor(() => expect(signals.length > 0).toBe(true));
    await userEvent.click(within(screen.getByRole("radiogroup", { name: "Statusfilter" })).getByRole("radio", { name: "Alle" }));
    await waitFor(() => expect(signals.every((signal) => signal.aborted)).toBe(true));
  });

  it.each(["table", "hosts"] as const)("never selects, hides or acts on a runtime-only row (%s layout)", async (layout) => {
    preferencesStore.set((p) => ({ ...p, stacksMode: "advanced", stacksLayout: layout }));
    const f = await fixture();
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    const name = await screen.findByText("edge-tools");
    const row = (name.closest("tr") ?? name.closest("li")) as HTMLElement;
    expect(within(row).queryByRole("checkbox") === null).toBe(true);
    expect(within(row).queryByRole("button", { name: /Weitere Aktionen/ }) === null).toBe(true);
    expect(within(row).queryByRole("link", { name: "Stack edge-tools öffnen" }) === null).toBe(true);
    const service = f.template.services.find((s) => s.containerId)!;
    expect(within(row).getByRole("link", { name: `Container ${service.containerName ?? service.name} des Dienstes ${service.name} öffnen` }).getAttribute("href")).toBe(`/containers/${encodeURIComponent(service.containerId!)}`);

    // Select all rows of the scope that contains the runtime-only row: exactly its tracked rows are selected.
    const block = layout === "hosts" ? (row.closest("[data-host-block]") as HTMLElement) : document.body;
    const selectAll = layout === "table" ? screen.getByRole("checkbox", { name: "Alle sichtbaren auswählen" }) : within(block).getByRole("checkbox", { name: /^Alle Stacks auf / });
    await userEvent.click(selectAll);
    const trackedRows = within(block).getAllByRole("link", { name: /^Stack .* öffnen$/ }).length;
    const bar = await screen.findByText(/Stacks? ausgewählt$/);
    expect(Number(/^(\d+)/.exec(bar.textContent ?? "")?.[1])).toBe(trackedRows);
    expect(within(row).queryByRole("checkbox") === null).toBe(true);
    if (layout === "hosts") {
      // The block counts its managed stacks only.
      expect(within(block).getByText(/Stacks? · \d+ laufen$/).textContent?.startsWith(`${trackedRows} Stack`)).toBe(true);
    }
    expect(hiddenStore.get().stacks.some((id) => id.includes("compose:"))).toBe(false);
  });

  it("sorts a runtime-only row by the project's update count", async () => {
    const f = await fixture();
    const quiet = (await f.adapter.listStacks()).find((s) => summarizeUpdates(s.services).pending === 0)!;
    // The name tie-breaker alone would put "alpha" first.
    const rows = [{ ...quiet, id: "h~compose:alpha", name: "alpha", runtimeOnly: true as const }, { ...quiet, id: "h~compose:zulu", name: "zulu", runtimeOnly: true as const, projectPending: 2 }];
    expect(sortStacks(rows, new Map(), { key: "updates", dir: "desc" }).map((s) => s.name)).toEqual(["zulu", "alpha"]);
  });

  it("counts a runtime-only row's updates by pending image references, as the hub does", async () => {
    const f = await fixture();
    const pending = f.template.services.find((s) => hasUpdate(s.update))!;
    // Three services share one pending image; a second pending image has no observed replica.
    const shared = ["a", "b", "c"].map((name) => ({ ...pending, name, ...(pending.containerId ? { containerId: `${pending.containerId}-${name}` } : {}) }));
    const row: Stack = { ...f.template, id: `${f.template.hostId}~compose:mixed`, name: "mixed", services: shared, labels: [], runtimeOnly: true, projectPending: 2 };
    f.read.mockImplementation(async (hostId: string) => (hostId === f.template.hostId ? [row] : []));
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    const chip = await screen.findByRole("button", { name: /^Update-Status für mixed: / });
    expect(chip.textContent?.includes("2 Updates")).toBe(true);
    const three = { ...row, id: "h~compose:three", name: "three", projectPending: 3 };
    expect(sortStacks([row, three], new Map(), { key: "updates", dir: "desc" }).map((s) => s.name)).toEqual(["three", "mixed"]);
  });
});
