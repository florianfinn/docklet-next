// Source: docklet-next/issues/682
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original regression tests for the full-screen agent progress.

import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "use-intl";
import { afterEach, expect, it, vi } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { AdapterContext } from "@/data/use-adapter";
import { createDisconnectedAdapter } from "@/data/disconnected-adapter";
import { registerIdentityLifetime } from "@/data/identity-lifetime";
import type { FleetStatus } from "@/domain/fleet-update";
import type { Host } from "@/domain/model";
import { FleetUpdateOverlay } from "./FleetUpdateOverlay";
import { followFleet } from "./fleet-follow";

const cleanups: (() => void)[] = [];
afterEach(() => { cleanup(); cleanups.splice(0).forEach(f => f()); followFleet(undefined); vi.useRealTimers(); });
const hosts = [{ id: "0", name: "Hub", color: "rgb(1, 1, 1)", agentVersion: "1.1.0" }, { id: "alpha", name: "Alpha", color: "rgb(2, 2, 2)", agentVersion: "1.0.0" }, { id: "beta", name: "Beta", color: "rgb(3, 3, 3)", agentVersion: "1.0.0" }, { id: "gamma", name: "Gamma", color: "rgb(4, 4, 4)", agentVersion: "1.2.0" }] as Host[];
const running: FleetStatus = { active: true, fleetId: "fleet", runId: "parent", phase: "agents", targetVersion: "1.1.0",
  hub: { environmentId: "0", opId: "hub", state: "settled", outcome: "healthy" },
  agents: [{ environmentId: "alpha", opId: "a", state: "reserved" }, { environmentId: "beta", opId: "b", state: "skipped", outcome: "skipped", code: "agent.unavailable" }, { environmentId: "gamma", opId: "c", state: "pending" }] };
const follow = (principalId = "operator") => followFleet({ fleetId: "fleet", principalId });
function mount(status: FleetStatus | (() => Promise<FleetStatus>), locale: "de" | "en-US" = "de", before?: React.ReactNode) {
  const listeners = new Set<() => void>(); let epoch = 0;
  const adapter = { ...createDisconnectedAdapter(), kind: "http" as const,
    getCurrentUser: vi.fn(async () => ({ id: "operator", isAdmin: true }) as never),
    listHosts: vi.fn(async () => hosts), getFleetUpdate: vi.fn(typeof status === "function" ? status : async () => status) };
  registerIdentityLifetime(adapter.subscribeChanges, { active: () => true, version: () => epoch, listen: f => { listeners.add(f); return () => listeners.delete(f); } });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } }); cleanups.push(() => client.clear());
  render(<QueryClientProvider client={client}><AdapterContext.Provider value={adapter}><IntlProvider locale={locale} messages={catalogs[locale]}>{before}<FleetUpdateOverlay /></IntlProvider></AdapterContext.Provider></QueryClientProvider>);
  return { adapter, replaceIdentity: () => { epoch++; listeners.forEach(f => f()); } };
}
const t = catalogs.de.settings.updates.fleet, run = catalogs.de.runMessages;
const rows = () => within(screen.getByRole("list", { name: t.targets })).getAllByRole("listitem").map(row => [row.textContent, row.getAttribute("data-state"), (row.querySelector("i") as HTMLElement | null)?.style.background ?? ""]);

it("shows the followed update full-screen with colour, truthful version evidence and state, and returns focus when it runs in the background", async () => {
  follow(); mount(running, "de", <button type="button">Vorher</button>);
  screen.getByRole("button", { name: "Vorher" }).focus();
  expect(await screen.findByRole("heading", { name: "Agenten werden auf 1.1.0 aktualisiert" }) !== null).toBe(true);
  await waitFor(() => expect(rows()).toEqual([
    [`HubHub1.1.0${run.fleet.settled} · ${run.selfUpdate.healthy}`, "settled", "rgb(1, 1, 1)"],
    [`Alpha1.0.0→1.1.0${run.fleet.reserved}`, "reserved", "rgb(2, 2, 2)"],
    [`Beta1.0.0${run.fleet.skipped}${catalogs.de.images.errors["agent_unavailable" as keyof typeof catalogs.de.images.errors] ?? ""}`, "skipped", "rgb(3, 3, 3)"],
    // Reported newer than the target: no update arrow, the worker skips it.
    [`Gamma1.2.0${run.fleet.pending}`, "pending", "rgb(4, 4, 4)"],
  ]));
  await userEvent.click(screen.getByRole("button", { name: t.background }));
  expect(screen.queryByRole("dialog") !== null).toBe(false);
  await waitFor(() => expect(document.activeElement?.textContent).toBe("Vorher"));
});
it("ends with the outcome, keeps the version evidence and a Done button", async () => {
  follow(); mount({ ...running, active: false, phase: "settled", outcome: "partial", agents: [{ environmentId: "alpha", opId: "a", state: "settled", outcome: "healthy" }] }, "en-US");
  expect(await screen.findByRole("heading", { name: catalogs["en-US"].runMessages.fleet.partial }) !== null).toBe(true);
  expect(within(screen.getByRole("list")).getAllByRole("listitem")[1]!.textContent?.startsWith("Alpha1.1.0")).toBe(true);
  await userEvent.click(screen.getByRole("button", { name: catalogs["en-US"].settings.updates.fleet.finish }));
  expect(screen.queryByRole("dialog") !== null).toBe(false);
});
it("keeps reading after a failed first status read until the followed plan arrives", async () => {
  follow(); let reads = 0;
  mount(async () => { if (++reads === 1) throw new Error("hub restarting"); return running; });
  expect(await screen.findByRole("heading", { name: t.agentsLoading }) !== null).toBe(true);
  expect(screen.getByRole("button", { name: t.background }) !== null).toBe(true);
  expect(await screen.findByRole("heading", { name: "Agenten werden auf 1.1.0 aktualisiert" }, { timeout: 5000 }) !== null).toBe(true);
});
it("stays hidden for another administrator's plan and during the hub phase; the same administrator's identity events keep following", async () => {
  follow("someone-else"); const a = mount(running);
  await waitFor(() => expect(a.adapter.getFleetUpdate).toHaveBeenCalled()); await act(async () => {});
  expect(screen.queryByRole("dialog") !== null).toBe(false);
  cleanup(); follow(); const b = mount({ ...running, phase: "hub" });
  await waitFor(() => expect(b.adapter.getFleetUpdate).toHaveBeenCalled()); await act(async () => {});
  expect(screen.queryByRole("dialog") !== null).toBe(false);
  // A reloaded adapter reports the same administrator as newly established; following must survive it.
  cleanup(); follow(); const c = mount(running);
  await screen.findByRole("dialog");
  act(() => c.replaceIdentity()); await act(async () => {});
  expect(screen.queryByRole("dialog") !== null).toBe(true);
  expect(JSON.parse(sessionStorage.getItem("docklet.fleet-follow") ?? "{}").fleetId).toBe("fleet");
});
it("ends following when the hub reports another plan or none", async () => {
  for (const status of [{ ...running, fleetId: "newer", runId: "newer-run" }, { active: false, agents: [] }] as FleetStatus[]) {
    follow(); const view = mount(status);
    await waitFor(() => expect(view.adapter.getFleetUpdate).toHaveBeenCalled());
    await waitFor(() => expect(sessionStorage.getItem("docklet.fleet-follow")).toBe(null));
    expect(screen.queryByRole("dialog") !== null).toBe(false);
    cleanup();
  }
});
it("a cached status from before following, with its refresh paused, does not end following", async () => {
  let reads = 0;
  const view = mount(async () => (++reads === 1 ? { active: false, agents: [] } : running));
  await waitFor(() => expect(view.adapter.getFleetUpdate).toHaveBeenCalledTimes(1)); await act(async () => {});
  // The cached empty read predates the start; the next fresh read finds the plan.
  follow(); await act(async () => {});
  expect(JSON.parse(sessionStorage.getItem("docklet.fleet-follow") ?? "{}").fleetId).toBe("fleet");
  expect(await screen.findByRole("heading", { name: "Agenten werden auf 1.1.0 aktualisiert" }, { timeout: 5000 }) !== null).toBe(true);
});
it("orders reads without the clock: a clock set back before or after following neither drops nor keeps the marker wrongly", async () => {
  const realNow = Date.now.bind(Date);
  try {
    // Before following: the cached empty read looks newer than the marker, yet it predates it.
    let reads = 0;
    const a = mount(async () => (++reads === 1 ? { active: false, agents: [] } : running));
    await waitFor(() => expect(a.adapter.getFleetUpdate).toHaveBeenCalledTimes(1)); await act(async () => {});
    vi.spyOn(Date, "now").mockImplementation(() => realNow() - 60_000);
    follow(); await act(async () => {});
    expect(JSON.parse(sessionStorage.getItem("docklet.fleet-follow") ?? "{}").fleetId).toBe("fleet");
    vi.restoreAllMocks(); cleanup(); followFleet(undefined);
    // After following: a fresh read of no plan after the reload ends following although its time is earlier.
    follow();
    vi.spyOn(Date, "now").mockImplementation(() => realNow() - 60_000);
    const b = mount({ active: false, agents: [] });
    await waitFor(() => expect(b.adapter.getFleetUpdate).toHaveBeenCalled());
    await waitFor(() => expect(sessionStorage.getItem("docklet.fleet-follow")).toBe(null));
    expect(screen.queryByRole("dialog") !== null).toBe(false);
  } finally { vi.restoreAllMocks(); }
});
it("returns focus to the main content when the previous element was disabled meanwhile", async () => {
  follow(); mount(running, "de", <><div id="main-content" tabIndex={-1}>Inhalt</div><button type="button">Vorher</button></>);
  const before = screen.getByRole("button", { name: "Vorher" }); before.focus();
  await screen.findByRole("heading", { name: "Agenten werden auf 1.1.0 aktualisiert" });
  before.setAttribute("disabled", "");
  await userEvent.click(screen.getByRole("button", { name: t.background }));
  await waitFor(() => expect(document.activeElement?.id).toBe("main-content"));
});
