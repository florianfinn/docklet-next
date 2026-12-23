// Source: docklet-next/issues/682
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original regression tests for the full-screen agent progress.

import { act, cleanup, render, renderHook, screen, waitFor, within } from "@testing-library/react";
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
import { FOLLOW_TTL, followFleet, useHasFleetMarker } from "./fleet-follow";

const cleanups: (() => void)[] = [];
afterEach(() => { cleanup(); cleanups.splice(0).forEach(f => f()); followFleet(undefined); vi.useRealTimers(); });
const hosts = [{ id: "0", name: "Hub", color: "rgb(1, 1, 1)", agentVersion: "1.1.0" }, { id: "alpha", name: "Alpha", color: "rgb(2, 2, 2)", agentVersion: "1.0.0" }, { id: "beta", name: "Beta", color: "rgb(3, 3, 3)", agentVersion: "1.0.0" }, { id: "gamma", name: "Gamma", color: "rgb(4, 4, 4)", agentVersion: "1.2.0" }] as Host[];
const running: FleetStatus = { active: true, fleetId: "fleet", runId: "parent", phase: "agents", targetVersion: "1.1.0",
  hub: { environmentId: "0", opId: "hub", state: "settled", outcome: "healthy" },
  agents: [{ environmentId: "alpha", opId: "a", state: "reserved" }, { environmentId: "beta", opId: "b", state: "skipped", outcome: "skipped", code: "agent.unavailable" }, { environmentId: "gamma", opId: "c", state: "pending" }] };
const follow = (principalId = "operator") => followFleet({ fleetId: "fleet", principalId });
function mount(status: FleetStatus | (() => Promise<FleetStatus>), locale: "de" | "en-US" = "de", before?: React.ReactNode, currentUser: () => Promise<never> = async () => ({ id: "operator", isAdmin: true }) as never, extra: object = {}) {
  const listeners = new Set<() => void>(); let epoch = 0;
  const adapter = { ...createDisconnectedAdapter(), kind: "http" as const,
    getCurrentUser: vi.fn(currentUser),
    listHosts: vi.fn(async () => hosts), getFleetUpdate: vi.fn(typeof status === "function" ? status : async () => status), ...extra };
  registerIdentityLifetime(adapter.subscribeChanges, { active: () => true, version: () => epoch, listen: f => { listeners.add(f); return () => listeners.delete(f); } });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } }); cleanups.push(() => client.clear());
  render(<QueryClientProvider client={client}><AdapterContext.Provider value={adapter}><IntlProvider locale={locale} messages={catalogs[locale]}>{before}<FleetUpdateOverlay /></IntlProvider></AdapterContext.Provider></QueryClientProvider>);
  return { adapter, replaceIdentity: () => { epoch++; listeners.forEach(f => f()); } };
}
const t = catalogs.de.settings.updates.fleet, run = catalogs.de.runMessages;
const rows = () => within(screen.getByRole("list", { name: t.targets })).getAllByRole("listitem").map(row => [row.textContent, row.getAttribute("data-state"), (row.querySelector("i") as HTMLElement | null)?.style.background ?? ""]);

it("shows the followed update full-screen with colour, truthful version evidence and state, and returns focus when it runs in the background", async () => {
  // Started in this tab: the marker appears after the page is up and focused.
  const f = mount(running, "de", <button type="button">Vorher</button>);
  screen.getByRole("button", { name: "Vorher" }).focus();
  await waitFor(() => expect(f.adapter.getCurrentUser).toHaveBeenCalled()); act(() => follow());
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
  const row = within(screen.getByRole("list")).getAllByRole("listitem")[1]!;
  expect(row.textContent?.startsWith("Alpha1.1.0")).toBe(true);
  // A long settled state wraps on its own line; the version badge stays on the host line.
  const badge = within(row).getByText("1.1.0"), state = within(row).getByText(new RegExp(catalogs["en-US"].runMessages.selfUpdate.healthy));
  expect([badge.parentElement === state.parentElement, state.parentElement === row, row.firstElementChild!.contains(badge)]).toEqual([false, true, true]);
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
it("stays hidden for another administrator's plan and during a hub phase whose screen was closed; the same administrator's identity events keep following", async () => {
  follow("someone-else"); const a = mount(running);
  await waitFor(() => expect(a.adapter.getFleetUpdate).toHaveBeenCalled()); await act(async () => {});
  expect(screen.queryByRole("dialog") !== null).toBe(false);
  const closedSnapshot = { state: { phase: "running", target: "1.1.0", opId: "hub", startedAt: Date.now(), online: true, targetSeen: false }, dismissed: true };
  const closedHub = { hubUpdateSession: { subscribe: () => () => {}, get: () => closedSnapshot } };
  cleanup(); follow(); const b = mount({ ...running, phase: "hub" }, "de", undefined, undefined, closedHub);
  await waitFor(() => expect(b.adapter.getFleetUpdate).toHaveBeenCalled()); await act(async () => {});
  expect(screen.queryByRole("dialog") !== null).toBe(false);
  // A reloaded adapter reports the same administrator as newly established; following must survive it.
  cleanup(); follow(); const c = mount(running);
  await screen.findByRole("dialog");
  act(() => c.replaceIdentity()); await act(async () => {});
  expect(screen.queryByRole("dialog") !== null).toBe(true);
  expect(JSON.parse(sessionStorage.getItem("docklet.fleet-follow") ?? "{}").fleetId).toBe("fleet");
});
it("a read without the followed plan keeps following and says so; only closing ends it", async () => {
  for (const status of [{ ...running, fleetId: "newer", runId: "newer-run" }, { active: false, agents: [] }] as FleetStatus[]) {
    follow(); const view = mount(status);
    await waitFor(() => expect(view.adapter.getFleetUpdate).toHaveBeenCalled());
    expect(await screen.findByText(t.agentsUnreportedHelp) !== null).toBe(true);
    expect(JSON.parse(sessionStorage.getItem("docklet.fleet-follow") ?? "{}").fleetId).toBe("fleet");
    await userEvent.click(screen.getByRole("button", { name: t.background }));
    expect([screen.queryByRole("dialog") !== null, sessionStorage.getItem("docklet.fleet-follow")]).toEqual([false, null]);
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
it("a slow read is not cancelled by the next poll, so the plan it reports appears", async () => {
  follow(); let reads = 0;
  mount(() => ++reads === 1 ? Promise.resolve({ active: false, agents: [] } as FleetStatus) : new Promise<FleetStatus>((resolve) => setTimeout(() => resolve(running), 4000)));
  expect(await screen.findByText(t.agentsUnreportedHelp) !== null).toBe(true);
  expect(await screen.findByRole("heading", { name: "Agenten werden auf 1.1.0 aktualisiert" }, { timeout: 12_000 }) !== null).toBe(true);
}, 20_000);
it("a failed read after an answer keeps saying the hub does not report the run", async () => {
  follow(); let reads = 0;
  mount(async () => { if (++reads === 1) return { active: false, agents: [] } as FleetStatus; throw new Error("offline"); });
  expect(await screen.findByText(t.agentsUnreportedHelp) !== null).toBe(true);
  await waitFor(() => expect(reads).toBeGreaterThan(1), { timeout: 5000 }); await act(async () => {});
  expect([screen.queryByText(t.agentsUnreportedHelp) !== null, screen.queryByText(t.agentsLoadingHelp) !== null]).toEqual([true, false]);
}, 10_000);
it("closes when the marker expires, even without another render", async () => {
  sessionStorage.setItem("docklet.fleet-follow", JSON.stringify({ fleetId: "fleet", principalId: "operator", at: Date.now() - FOLLOW_TTL + 600 }));
  mount(async () => ({ active: false, agents: [] }) as FleetStatus);
  expect(await screen.findByRole("dialog") !== null).toBe(true);
  await waitFor(() => expect(screen.queryByRole("dialog") !== null).toBe(false), { timeout: 2000 });
});
it("returns focus to the main content when the previous element was disabled meanwhile", async () => {
  const f = mount(running, "de", <><div id="main-content" tabIndex={-1}>Inhalt</div><button type="button">Vorher</button></>);
  const before = screen.getByRole("button", { name: "Vorher" }); before.focus();
  await waitFor(() => expect(f.adapter.getCurrentUser).toHaveBeenCalled()); act(() => follow());
  await screen.findByRole("heading", { name: "Agenten werden auf 1.1.0 aktualisiert" });
  before.setAttribute("disabled", "");
  await userEvent.click(screen.getByRole("button", { name: t.background }));
  await waitFor(() => expect(document.activeElement?.id).toBe("main-content"));
});

it("keeps the loading screen up while the reloaded tab still reads its user, without reading the plan", async () => {
  let signIn!: (value: never) => void;
  follow(); const f = mount(running, "de", undefined, () => new Promise<never>(resolve => { signIn = resolve; }));
  expect(screen.getByRole("heading", { name: t.agentsLoading }) !== null).toBe(true);
  expect(f.adapter.getFleetUpdate).not.toHaveBeenCalled();
  await act(async () => { signIn({ id: "operator", isAdmin: true } as never); });
  expect(await screen.findByRole("heading", { name: "Agenten werden auf 1.1.0 aktualisiert" }) !== null).toBe(true);
});
it("drops the loading screen when the reloaded tab belongs to another administrator", async () => {
  follow("someone-else"); mount(running);
  expect(screen.getByRole("heading", { name: t.agentsLoading }) !== null).toBe(true);
  await waitFor(() => expect(screen.queryByRole("dialog") === null).toBe(true));
});
it("the unbound marker check also ends at expiry without another render", async () => {
  sessionStorage.setItem("docklet.fleet-follow", JSON.stringify({ fleetId: "fleet", principalId: "operator", at: Date.now() - FOLLOW_TTL + 300 }));
  const { result } = renderHook(() => useHasFleetMarker());
  expect(result.current).toBe(true);
  await waitFor(() => expect(result.current).toBe(false), { timeout: 2000 });
});
it("a reloaded tab whose user is still pending closes the loading screen when the marker expires", async () => {
  sessionStorage.setItem("docklet.fleet-follow", JSON.stringify({ fleetId: "fleet", principalId: "operator", at: Date.now() - FOLLOW_TTL + 600 }));
  mount(running, "de", undefined, () => new Promise<never>(() => {}));
  expect(screen.getByRole("heading", { name: t.agentsLoading }) !== null).toBe(true);
  await waitFor(() => expect(screen.queryByRole("dialog") === null).toBe(true), { timeout: 2000 });
});
it("after the reload keeps the view while the plan still reports its hub phase, and opens without a fade", async () => {
  follow(); const f = mount({ ...running, phase: "hub" });
  await waitFor(() => expect(f.adapter.getFleetUpdate).toHaveBeenCalled()); await act(async () => {});
  const dialog = screen.getByRole("dialog");
  expect([dialog.textContent?.includes("Agenten werden auf 1.1.0 aktualisiert"), dialog.style.animation]).toEqual([true, "none"]);
});
it("says the hub is still finishing while the plan reports its hub phase, and that it is updated once the agents run", async () => {
  const description = async () => { await screen.findByRole("list", { name: t.targets }); return screen.getByRole("dialog").querySelector("p")?.textContent; };
  follow(); mount({ ...running, phase: "hub", hub: { environmentId: "0", opId: "hub", state: "reserved" } });
  expect(await description()).toBe(t.agentsHubFinishingHelp);
  cleanup(); follow(); mount(running);
  expect(await description()).toBe(t.agentsRunningHelp);
});
it("shows only the target for a waiting host that reports no version yet, and keeps \"version unknown\" for a skipped one", async () => {
  const reconnecting = hosts.map(h => h.id === "alpha" || h.id === "beta" ? { ...h, agentVersion: "" } : h);
  follow(); mount(running, "de", undefined, undefined, { listHosts: vi.fn(async () => reconnecting) });
  await waitFor(() => expect(rows().map(row => row[0]).slice(1, 3)).toEqual([`Alpha→1.1.0${run.fleet.reserved}`, `Beta${t.versionUnknown}${run.fleet.skipped}${catalogs.de.images.errors["agent_unavailable" as keyof typeof catalogs.de.images.errors] ?? ""}`]));
});
it("keeps the loading text until the host list is read, so rows never show bare host IDs", async () => {
  let resolve: (value: Host[]) => void = () => {};
  follow(); const f = mount(running, "de", undefined, undefined, { listHosts: vi.fn(() => new Promise<Host[]>(r => { resolve = r; })) });
  await waitFor(() => expect(f.adapter.getFleetUpdate).toHaveBeenCalled()); await act(async () => {});
  expect([screen.getByRole("heading", { name: t.agentsLoading }) !== null, screen.queryByRole("list", { name: t.targets }) === null, screen.queryByText(t.versionUnknown) === null]).toEqual([true, true, true]);
  await act(async () => resolve(hosts));
  await waitFor(() => expect(rows().map(row => row[0]).slice(0, 2)).toEqual([`HubHub1.1.0${run.fleet.settled} · ${run.selfUpdate.healthy}`, `Alpha1.0.0→1.1.0${run.fleet.reserved}`]));
});
