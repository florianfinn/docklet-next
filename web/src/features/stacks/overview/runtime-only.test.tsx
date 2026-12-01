// Source: docklet-next/issues/724
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original runtime-only stack regressions for Stacks → Updates (#724 item 1).

import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { DockletAdapter } from "@/data/adapter";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { simulationStore } from "@/data/demo/simulation";
import type { Stack } from "@/domain/model";
import { summarizeUpdates } from "@/domain/updates";
import { hiddenStore } from "@/shared/preferences/hidden-store";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { renderRoutes } from "@/test/render";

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
    expect(badges()).toEqual([]);
  });

  it("joins the preselected Updates filter; tracked names win on the same host only, and leaving the filter drops the rows", async () => {
    const f = await fixture();
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    expect(await screen.findByText("edge-tools")).not.toBe(null);
    await waitFor(() => expect(badges().length).toBe(2));
    // The collision on the template's host is dropped; the same name on another host stays.
    expect(screen.queryByText(f.template.name.toUpperCase())).toBe(null);
    expect(f.read.mock.calls.map((call) => call[0])).toContain(f.otherHost);
    await userEvent.click(within(screen.getByRole("radiogroup", { name: "Statusfilter" })).getByRole("radio", { name: "Alle" }));
    await waitFor(() => expect(badges()).toEqual([]));
    expect(screen.queryByText("edge-tools")).toBe(null);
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
    release([{ ...f.template, id: `${f.template.hostId}~compose:late`, name: "late-project", labels: [], runtimeOnly: true }]);
    await late;
    if (!leave) expect(await screen.findByText("late-project")).not.toBe(null);
    else {
      // The scoped list stays rendered: the other host's tracked stacks with updates are shown.
      await waitFor(() => expect(screen.getAllByRole("link", { name: /^Stack .* öffnen$/ }).length > 0).toBe(true));
      await new Promise((resolve) => setTimeout(resolve, 50));
      expect(screen.queryByText("late-project")).toBe(null);
    }
  });

  it.each(["table", "hosts"] as const)("never selects, hides or acts on a runtime-only row (%s layout)", async (layout) => {
    preferencesStore.set((p) => ({ ...p, stacksMode: "advanced", stacksLayout: layout }));
    const f = await fixture();
    renderRoutes([{ path: "/stacks", element: <StacksPage /> }], ["/stacks?status=updates"], f.adapter);
    const name = await screen.findByText("edge-tools");
    const row = (name.closest("tr") ?? name.closest("li")) as HTMLElement;
    expect(within(row).queryByRole("checkbox")).toBe(null);
    expect(within(row).queryByRole("button", { name: /Weitere Aktionen/ })).toBe(null);
    expect(within(row).queryByRole("link", { name: "Stack edge-tools öffnen" })).toBe(null);
    const service = f.template.services.find((s) => s.containerId)!;
    expect(within(row).getByRole("link", { name: `Container des Dienstes ${service.name} öffnen` }).getAttribute("href")).toBe(`/containers/${encodeURIComponent(service.containerId!)}`);

    // Select all rows of the scope that contains the runtime-only row: exactly its tracked rows are selected.
    const block = layout === "hosts" ? (row.closest("[data-host-block]") as HTMLElement) : document.body;
    const selectAll = layout === "table" ? screen.getByRole("checkbox", { name: "Alle sichtbaren auswählen" }) : within(block).getByRole("checkbox", { name: /^Alle Stacks auf / });
    await userEvent.click(selectAll);
    const trackedRows = within(block).getAllByRole("link", { name: /^Stack .* öffnen$/ }).length;
    const bar = await screen.findByText(/Stacks? ausgewählt$/);
    expect(Number(/^(\d+)/.exec(bar.textContent ?? "")?.[1])).toBe(trackedRows);
    expect(within(row).queryByRole("checkbox")).toBe(null);
    expect(hiddenStore.get().stacks.some((id) => id.includes("compose:"))).toBe(false);
  });
});
