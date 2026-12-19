// Source: docklet-next/issues/682
// Revision: 99c1b0b8c4dfe56182c72749e092b08202436fa5
// Retrieved: 2026-11-27
// License: Apache-2.0
// Deviations: Original combined update web control and progress; #797 admission preview gate.

import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "use-intl";
import { MemoryRouter } from "react-router";
import { afterEach, expect, it, vi } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { AdapterContext } from "@/data/use-adapter";
import { createDisconnectedAdapter } from "@/data/disconnected-adapter";
import { registerIdentityLifetime } from "@/data/identity-lifetime";
import { AdapterOutcomeError } from "@/data/capability";
import type { SelfUpdateCheck } from "@/domain/self-update";
import type { FleetPreview, FleetStatus } from "@/domain/fleet-update";
import type { Host } from "@/domain/model";
import { UpdateEverything } from "./UpdateEverything";
import { followFleet } from "@/shared/components/updates/fleet-follow";
import { selfUpdateQueryKey } from "@/shared/components/updates/use-self-update-check";

const active: FleetStatus = { active: true, fleetId: "fleet", runId: "parent", phase: "agents", targetVersion: "1.0.1", hub: { environmentId: "0", opId: "hub", state: "skipped", outcome: "current" }, agents: [{ environmentId: "example", opId: "agent", runId: "child", state: "skipped", outcome: "skipped", code: "update.hub-failed" }] };
const cleanups: (() => void)[] = [];
afterEach(() => { cleanup(); cleanups.splice(0).forEach(f => f()); vi.useRealTimers(); followFleet(undefined); });
const hubCheck = (state: "available" | "current"): SelfUpdateCheck => ({ version: "1.0.0", eligibility: state === "available" ? { state, candidate: { version: "1.0.1" }, manual: [] } : { state, manual: [] } });
// Shaped like the hub's agent check: an agent behind the hub is offered the hub version; one at the hub level waits for a newer hub.
const agentCheck = (hubState: "available" | "current", behind: boolean): SelfUpdateCheck => behind
  ? { version: "0.9.0", eligibility: { state: "available", candidate: { version: "1.0.0" }, manual: [] } }
  : hubState === "available" ? { version: "1.0.0", eligibility: { state: "not-eligible", code: "update.requires-hub-update", candidate: { version: "1.0.1" }, manual: [] } } : { version: "1.0.0", eligibility: { state: "current", manual: [] } };
function mount(hubState: "available" | "current" = "available", agentAvailable = true, status: FleetStatus = { active: false, agents: [] }, admin = true, currentAgents = 0, held?: Promise<SelfUpdateCheck>, fleet?: { hosts: Host[]; checks: Record<string, SelfUpdateCheck> }) {
  let epoch = 0, enabled = true; const listeners = new Set<() => void>();
  const adapter = { ...createDisconnectedAdapter(), kind: "http" as const,
    getCurrentUser: vi.fn(async () => ({ id: "operator", isAdmin: admin }) as never),
    listHosts: vi.fn(async () => fleet?.hosts ?? [{ id: "0", name: "Hub" }, { id: "example", name: "Example agent" }, ...Array.from({ length: currentAgents }, (_, i) => ({ id: `current-${i}`, name: `Current ${i}` }))] as Host[]),
    getCapability: vi.fn(async (operationId: string, resourceRef = { kind: "hub" as const, id: "0" }) => ({ operationId, resourceRef, available: admin })),
    getSelfUpdate: vi.fn(async (host: string): Promise<SelfUpdateCheck> => held && host === "current-0" ? held : host === "0" ? hubCheck(hubState) : fleet ? fleet.checks[host] ?? Promise.reject(new Error("agent unreachable")) : agentCheck(hubState, host === "example" && agentAvailable)),
    getFleetUpdate: vi.fn(async () => status),
    updateEverything: vi.fn(async () => ({ fleetId: "fleet", runId: "parent", hubPhase: "current" as const })),
    // The hub's admission preview; by default it names every agent its version check reported.
    getFleetPreview: vi.fn(async (): Promise<FleetPreview> => ({ targetVersion: "1.0.0", below: (fleet?.hosts ?? [{ id: "example" }]).map(h => h.id).filter(id => id !== "0") })),
  };
  registerIdentityLifetime(adapter.subscribeChanges, { active: () => enabled, version: () => epoch, listen: f => { listeners.add(f); return () => listeners.delete(f); } });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } }); cleanups.push(() => client.clear());
  render(<QueryClientProvider client={client}><AdapterContext.Provider value={adapter}><IntlProvider locale="de" messages={catalogs.de}><MemoryRouter><UpdateEverything /></MemoryRouter></IntlProvider></AdapterContext.Provider></QueryClientProvider>);
  return { adapter, client, logout: () => { enabled = false; epoch++; listeners.forEach(f => f()); } };
}
it.each([["available", false, true], ["current", true, true], ["current", false, false]] as const)("visibility: hub %s, agent available %s", async (hub, agent, visible) => {
  const f = mount(hub, agent); await waitFor(() => expect(f.adapter.getSelfUpdate).toHaveBeenCalledTimes(2));
  await act(async () => {});
  expect(screen.queryByRole("button", { name: "Hub und Agenten aktualisieren" }) !== null).toBe(visible);
});
it("hides the control for non-administrators", async () => {
  const f = mount("available", true, undefined, false); await waitFor(() => expect(f.adapter.getCurrentUser).toHaveBeenCalled());
  expect(screen.queryByRole("button", { name: "Hub und Agenten aktualisieren" }) !== null).toBe(false);
  expect(f.adapter.getSelfUpdate).not.toHaveBeenCalled(); expect(f.adapter.getFleetUpdate).not.toHaveBeenCalled();
});
it("confirms the shown target once with no-rollback and backup link", async () => {
  const f = mount(); const button = await screen.findByRole("button", { name: "Hub und Agenten aktualisieren" });
  await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false)); fireEvent.click(button);
  const dialog = screen.getByRole("alertdialog");
  expect(dialog.textContent).toContain("1.0.1"); expect(dialog.textContent).toContain(catalogs.de.settings.updates.selfUpdate.noRollback);
  expect(within(dialog).getByRole("link").getAttribute("href")).toBe("/hub-backups");
  fireEvent.click(within(dialog).getByRole("button", { name: catalogs.de.settings.updates.selfUpdate.confirm }));
  await waitFor(() => expect(f.adapter.updateEverything).toHaveBeenCalledExactlyOnceWith("1.0.1"));
  // This tab follows the started update full-screen, across the reload after the hub update.
  await waitFor(() => expect(JSON.parse(sessionStorage.getItem("docklet.fleet-follow") ?? "{}")).toMatchObject({ fleetId: "fleet", principalId: "operator" }));
});
it.each([false, true])("holds the control throughout start recovery, then shows the error (another plan active: %s)", async otherActive => {
  const f = mount();
  let rejectStart!: (error: unknown) => void;
  f.adapter.updateEverything.mockImplementationOnce(() => new Promise((_, reject) => { rejectStart = reject; }));
  await confirmDialog();
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: catalogs.de.settings.updates.selfUpdate.confirm }));
  await waitFor(() => expect(f.adapter.updateEverything).toHaveBeenCalledExactlyOnceWith("1.0.1"));
  const button = screen.getByRole<HTMLButtonElement>("button", { name: "Hub und Agenten aktualisieren" });
  expect(button.disabled).toBe(true);
  if (otherActive) {
    f.adapter.getFleetUpdate.mockResolvedValue({ ...active, fleetId: "other", requestId: "other-tab" });
    await act(async () => { await f.client.invalidateQueries({ queryKey: ["fleet-update"] }); });
    await screen.findByText(/Example agent/);
    expect(button.disabled).toBe(true);
  }
  expect(sessionStorage.getItem("docklet.fleet-follow")).toBeNull();
  await act(async () => { rejectStart(new AdapterOutcomeError({ kind: "error", code: "http.error", status: 503 })); });
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toBe(catalogs.de.common.commandErrors.failed);
  expect(button.disabled).toBe(otherActive);
  expect(sessionStorage.getItem("docklet.fleet-follow")).toBeNull();
});
it("rereads progress after a failed start, so a plan that runs meanwhile holds the control", async () => {
  const f = mount();
  let rejectStart!: (error: unknown) => void;
  f.adapter.updateEverything.mockImplementationOnce(() => new Promise((_, reject) => { rejectStart = reject; }));
  await confirmDialog();
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: catalogs.de.settings.updates.selfUpdate.confirm }));
  await waitFor(() => expect(f.adapter.updateEverything).toHaveBeenCalledExactlyOnceWith("1.0.1"));
  const reads = f.adapter.getFleetUpdate.mock.calls.length;
  f.adapter.getFleetUpdate.mockResolvedValue({ ...active, fleetId: "other", requestId: "other-tab" });
  await act(async () => { rejectStart(new AdapterOutcomeError({ kind: "error", code: "http.error", status: 503 })); });
  await screen.findByRole("alert");
  await waitFor(() => expect(f.adapter.getFleetUpdate.mock.calls.length).toBeGreaterThan(reads));
  await screen.findByText(/Example agent/);
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Hub und Agenten aktualisieren" }).disabled).toBe(true);
});
const rowsOf = () => within(within(screen.getByRole("alertdialog")).getByRole("list", { name: catalogs.de.settings.updates.fleet.targets })).getAllByRole("listitem");
const summary = (row: HTMLElement) => [row.textContent, row.getAttribute("data-status"), (row.querySelector("i") as HTMLElement | null)?.style.background ?? ""];
async function confirmDialog() {
  const button = await screen.findByRole("button", { name: "Hub und Agenten aktualisieren" });
  await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false)); fireEvent.click(button);
}
const fleetHosts = [{ id: "0", name: "Hub", color: "rgb(1, 1, 1)" }, { id: "waiting", name: "Waiting", color: "rgb(2, 2, 2)" }, { id: "behind", name: "Behind", color: "rgb(3, 3, 3)" }, { id: "busy", name: "Busy", color: "rgb(4, 4, 4)" }, { id: "custom", name: "Custom", color: "rgb(5, 5, 5)" }, { id: "down", name: "Down", color: "rgb(6, 6, 6)" }] as Host[];
it("hub update: every agent below the target is listed with colour and version change, refusals and unknown ones are marked", async () => {
  mount("available", true, undefined, true, 0, undefined, { hosts: fleetHosts, checks: {
    waiting: { version: "1.0.0", eligibility: { state: "not-eligible", code: "update.requires-hub-update", candidate: { version: "1.0.1" }, manual: [] } },
    behind: { version: "0.9.0", eligibility: { state: "available", candidate: { version: "1.0.0" }, manual: [] } },
    busy: { version: "0.9.0", eligibility: { state: "not-eligible", code: "host.busy", candidate: { version: "1.0.0" }, manual: [] }, operation: { opId: "busy-op", phase: "helper-started", targetVersion: "1.0.0", helperRunning: true } },
    custom: { version: "0.9.0", eligibility: { state: "not-eligible", code: "update.self-custom-image", manual: [] } },
  } });
  await confirmDialog();
  expect(rowsOf().map(summary)).toEqual([
    ["HubHub1.0.0→1.0.1", "update", "rgb(1, 1, 1)"],
    ["Waiting1.0.0→1.0.1", "update", "rgb(2, 2, 2)"],
    ["Behind0.9.0→1.0.1", "update", "rgb(3, 3, 3)"],
    ["Busy0.9.0→1.0.1", "update", "rgb(4, 4, 4)"],
    ["Custom0.9.0wird übersprungen", "skip", "rgb(5, 5, 5)"],
    ["DownVersion unbekannt", "unknown", "rgb(6, 6, 6)"],
  ]);
});
it("current hub: with an available agent, a busy or older agent reported current is previewed as updating; one at the hub stays", async () => {
  const f = mount("current", true, undefined, true, 0, undefined, { hosts: fleetHosts.slice(0, 4), checks: {
    waiting: { version: "1.0.0", eligibility: { state: "current", manual: [] } },
    behind: { version: "0.9.0", eligibility: { state: "current", manual: [] } },
    busy: { version: "0.9.0", eligibility: { state: "available", candidate: { version: "1.0.0" }, manual: [] } },
  } });
  await confirmDialog();
  expect(rowsOf().map(summary)).toEqual([["Behind0.9.0→1.0.0", "update", "rgb(3, 3, 3)"], ["Busy0.9.0→1.0.0", "update", "rgb(4, 4, 4)"], ["Waiting1.0.0aktuell", "current", "rgb(2, 2, 2)"]]);
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: catalogs.de.settings.updates.selfUpdate.confirm }));
  await waitFor(() => expect(f.adapter.updateEverything).toHaveBeenCalledExactlyOnceWith("1.0.0"));
});
it("bounds the whole dialog to the viewport so the footer stays reachable", async () => {
  mount("available", true, undefined, true, 12);
  await confirmDialog();
  const classes = screen.getByRole("alertdialog").className.split(" ");
  expect([classes.includes("max-h-[calc(100dvh-2rem)]"), classes.includes("overflow-y-auto")]).toEqual([true, true]);
});
it.each<[string, SelfUpdateCheck["eligibility"]]>([["busy", { state: "not-eligible", code: "host.busy", candidate: { version: "1.0.0" }, manual: [] }], ["reported current", { state: "current", manual: [] }]])("current hub: a behind agent whose own check is %s does not offer the action alone, like before", async (_, eligibility) => {
  const f = mount("current", true, undefined, true, 0, undefined, { hosts: [fleetHosts[0]!, fleetHosts[2]!], checks: {
    behind: { version: "0.9.0", eligibility, ...(eligibility.state === "not-eligible" ? { operation: { opId: "busy-op", phase: "helper-started" as const, targetVersion: "1.0.0", helperRunning: true } } : {}) },
  } });
  await waitFor(() => expect(f.adapter.getSelfUpdate).toHaveBeenCalledTimes(2));
  await act(async () => {});
  expect(screen.queryByRole("button", { name: "Hub und Agenten aktualisieren" }) !== null).toBe(false);
});
it.each([["compatible", undefined], ["below the minimum contract", "update-required"]] as const)("current hub: a behind agent that would only be skipped (%s) does not offer the action", async (_, status) => {
  const f = mount("current", true, undefined, true, 0, undefined, { hosts: [fleetHosts[0]!, { ...fleetHosts[4]!, ...(status ? { status } : {}) }], checks: {
    custom: { version: "0.9.0", eligibility: { state: "not-eligible", code: "update.self-custom-image", manual: [] } },
  } });
  await waitFor(() => expect(f.adapter.getSelfUpdate).toHaveBeenCalledTimes(2));
  await act(async () => {});
  expect(screen.queryByRole("button", { name: "Hub und Agenten aktualisieren" }) !== null).toBe(false);
});
it("current hub: an agent below the minimum contract neither admits the action nor shows as updating", async () => {
  const f = mount("current", true, undefined, true, 0, undefined, { hosts: [fleetHosts[0]!, { ...fleetHosts[4]!, status: "update-required" }], checks: {
    custom: { version: "0.9.0", eligibility: { state: "not-eligible", code: "update.self-custom-image", manual: [] } },
  } });
  await waitFor(() => expect(f.adapter.getSelfUpdate).toHaveBeenCalledTimes(2));
  await act(async () => {});
  expect(screen.queryByRole("button", { name: "Hub und Agenten aktualisieren" }) !== null).toBe(false);
});
it("hub update: agents below the minimum contract are listed as skipped, also on the target version", async () => {
  mount("available", true, undefined, true, 0, undefined, { hosts: [fleetHosts[0]!, { ...fleetHosts[2]!, status: "update-required" }, { ...fleetHosts[1]!, status: "update-required" }], checks: {
    behind: { version: "0.9.0", eligibility: { state: "available", candidate: { version: "1.0.0" }, manual: [] } },
    waiting: { version: "1.0.1", eligibility: { state: "current", manual: [] } },
  } });
  await confirmDialog();
  expect(rowsOf().map(summary)).toEqual([["HubHub1.0.0→1.0.1", "update", "rgb(1, 1, 1)"], ["Behind0.9.0wird übersprungen", "skip", "rgb(3, 3, 3)"], ["Waiting1.0.1wird übersprungen", "skip", "rgb(2, 2, 2)"]]);
});
it("closes an open confirmation when the hub target changes", async () => {
  const f = mount("available");
  await confirmDialog();
  f.adapter.getSelfUpdate.mockImplementation(async (host: string) => host === "0" ? { version: "1.0.0", eligibility: { state: "available", candidate: { version: "1.0.2" }, manual: [] } } : agentCheck("available", true));
  await act(async () => { await f.client.invalidateQueries(); });
  await waitFor(() => expect(screen.queryByRole("alertdialog") !== null).toBe(false));
  expect(f.adapter.updateEverything).not.toHaveBeenCalled();
});
it.each<[string, FleetPreview | Error]>([
  ["names no agent", { targetVersion: "1.0.0", below: [] }], ["names another agent", { targetVersion: "1.0.0", below: ["other"] }],
  ["targets another version", { targetVersion: "1.0.1", below: ["example"] }], ["fails", new Error("hub unreachable")],
])("current hub: a stale online agent with an available check is not offered when the hub's admission preview %s", async (_, preview) => {
  const f = mount("current", true);
  f.adapter.getFleetPreview.mockImplementation(async () => { if (preview instanceof Error) throw preview; return preview; });
  await waitFor(() => expect(f.adapter.getFleetPreview).toHaveBeenCalled()); await act(async () => {});
  expect(screen.queryByRole("button", { name: "Hub und Agenten aktualisieren" }) !== null).toBe(false);
});
it("current hub: a replaced agent registration gets a fresh preview before the action is offered again", async () => {
  const hosts = [{ id: "0", name: "Hub" }, { id: "alpha", name: "Alpha", identity: "alpha-1" }, { id: "beta", name: "Beta", identity: "beta-1" }] as Host[];
  const behind: SelfUpdateCheck = { version: "0.9.0", eligibility: { state: "available", candidate: { version: "1.0.0" }, manual: [] } };
  const f = mount("current", true, undefined, true, 0, undefined, { hosts, checks: { alpha: behind, beta: behind } });
  f.adapter.getFleetPreview.mockResolvedValueOnce({ targetVersion: "1.0.0", below: ["alpha"] });
  expect(await screen.findByRole("button", { name: "Hub und Agenten aktualisieren" }) !== null).toBe(true);
  // Alpha is replaced by an incompatible agent under the same id; beta keeps the preview enabled.
  f.adapter.getFleetPreview.mockResolvedValue({ targetVersion: "1.0.0", below: [] });
  f.adapter.listHosts.mockResolvedValue([hosts[0]!, { ...hosts[1]!, identity: "alpha-2" }, hosts[2]!]);
  await act(async () => { await f.client.invalidateQueries({ queryKey: ["hosts"] }); });
  await waitFor(() => expect(f.adapter.getFleetPreview).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Hub und Agenten aktualisieren" }) !== null).toBe(false));
});
it("current hub: a preview paused offline after a replaced registration keeps the action disabled", async () => {
  const hosts = [{ id: "0", name: "Hub" }, { id: "alpha", name: "Alpha", identity: "alpha-1" }, { id: "beta", name: "Beta", identity: "beta-1" }] as Host[];
  const behind: SelfUpdateCheck = { version: "0.9.0", eligibility: { state: "available", candidate: { version: "1.0.0" }, manual: [] } };
  const f = mount("current", true, undefined, true, 0, undefined, { hosts, checks: { alpha: behind, beta: behind } });
  f.adapter.getFleetPreview.mockResolvedValue({ targetVersion: "1.0.0", below: ["alpha"] });
  const button = await screen.findByRole("button", { name: "Hub und Agenten aktualisieren" }) as HTMLButtonElement;
  await waitFor(() => expect(button.disabled).toBe(false));
  cleanups.push(() => onlineManager.setOnline(true));
  // The replacement's check has answered; the browser is offline when the new preview read would start.
  const replaced = { ...hosts[1]!, identity: "alpha-2" };
  f.client.setQueryData(selfUpdateQueryKey("alpha", replaced), behind);
  // The host list read reports the replacement; the browser goes offline while it answers.
  f.adapter.listHosts.mockImplementation(async () => { onlineManager.setOnline(false); return [hosts[0]!, replaced, hosts[2]!]; });
  await act(async () => { await f.client.invalidateQueries({ queryKey: ["hosts"] }); });
  await waitFor(() => expect(onlineManager.isOnline()).toBe(false)); await act(async () => {});
  expect(f.adapter.getFleetPreview).toHaveBeenCalledTimes(1);
  await waitFor(() => { const now = screen.queryByRole("button", { name: "Hub und Agenten aktualisieren" }) as HTMLButtonElement | null; expect(now === null || now.disabled).toBe(true); });
});
it("a hub that turns from current to available is offered its update, not held by the earlier agent preview", async () => {
  const f = mount("current", true);
  const button = await screen.findByRole("button", { name: "Hub und Agenten aktualisieren" }) as HTMLButtonElement;
  await waitFor(() => expect(button.disabled).toBe(false));
  f.adapter.getSelfUpdate.mockImplementation(async (host: string) => host === "0" ? hubCheck("available") : agentCheck("available", true));
  await act(async () => { await f.client.invalidateQueries(); });
  await waitFor(() => { const now = screen.getByRole("button", { name: "Hub und Agenten aktualisieren" }) as HTMLButtonElement; expect(now.disabled).toBe(false); });
  fireEvent.click(screen.getByRole("button", { name: "Hub und Agenten aktualisieren" }));
  expect(screen.getByRole("alertdialog").textContent).toContain("1.0.1");
});
it("hub update: the offer does not wait for the admission preview, which only a current hub reads", async () => {
  const f = mount("available", true); await confirmDialog();
  expect(f.adapter.getFleetPreview).not.toHaveBeenCalled();
});
it("renders names, German reason, child link and settled result; dismissal hides it", async () => {
  mount("current", true, { ...active, active: false, phase: "settled", outcome: "partial" });
  await screen.findByText(catalogs.de.runMessages.fleet.partial);
  // The skipped state is named once; the reason line says why.
  expect(screen.getByText(/Example agent/).textContent?.split("Übersprungen").length).toBe(2);
  expect(screen.queryByText(catalogs.de.images.errors["update_hub-failed"]) !== null).toBe(true);
  expect(screen.queryByRole("button", { name: "Update-Aktivität für Example agent anzeigen" }) !== null).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Ausblenden" }));
  expect(screen.queryByText(catalogs.de.runMessages.fleet.partial) !== null).toBe(false);
});
it("polls active status at 3 seconds, stops at settlement and clears on logout", async () => {
  vi.useFakeTimers();
  const f = mount("current", true, active);
  await act(async () => { await vi.advanceTimersByTimeAsync(1); });
  await act(async () => { await vi.advanceTimersByTimeAsync(1); });
  f.adapter.getFleetUpdate.mockResolvedValue({ ...active, active: false, phase: "settled", outcome: "success" });
  await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
  expect(f.adapter.getFleetUpdate).toHaveBeenCalledTimes(2);
  expect(screen.queryByText(catalogs.de.runMessages.fleet.success) !== null).toBe(true);
  await act(async () => { await vi.advanceTimersByTimeAsync(9000); });
  expect(f.adapter.getFleetUpdate).toHaveBeenCalledTimes(2);
  act(() => f.logout()); expect(screen.queryByText(/Example agent/) !== null).toBe(false);
  await act(async () => { await vi.advanceTimersByTimeAsync(6000); }); expect(f.adapter.getFleetUpdate).toHaveBeenCalledTimes(2);
});
it.each(["available", "current"] as const)("offers no preview before every agent was read (hub %s)", async hub => {
  let release!: (value: SelfUpdateCheck) => void;
  const held = new Promise<SelfUpdateCheck>(resolve => { release = resolve; });
  mount(hub, true, undefined, true, 1, held);
  const button = await screen.findByRole("button", { name: "Hub und Agenten aktualisieren" });
  await act(async () => {});
  expect((button as HTMLButtonElement).disabled).toBe(true);
  fireEvent.click(button);
  expect(screen.queryByRole("alertdialog") !== null).toBe(false);
  // The delayed agent also follows; the confirmation counts it.
  await act(async () => { release({ version: "0.9.0", eligibility: { state: "available", candidate: { version: "1.0.0" }, manual: [] } }); });
  await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(button);
  expect(rowsOf().filter(row => row.textContent?.startsWith("Current 0")).map(row => row.getAttribute("data-status"))).toEqual(["update"]);
});
