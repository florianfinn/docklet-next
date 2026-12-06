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
afterEach(() => { cleanup(); cleanups.splice(0).forEach(f => f()); followFleet(undefined); });
const hosts = [{ id: "0", name: "Hub", color: "rgb(1, 1, 1)", agentVersion: "1.1.0" }, { id: "unraid", name: "Unraid", color: "rgb(2, 2, 2)", agentVersion: "1.0.0" }, { id: "ionos", name: "Ionos", color: "rgb(3, 3, 3)", agentVersion: "1.0.0" }] as Host[];
const running: FleetStatus = { active: true, fleetId: "fleet", runId: "parent", phase: "agents", targetVersion: "1.1.0",
  hub: { environmentId: "0", opId: "hub", state: "settled", outcome: "healthy" },
  agents: [{ environmentId: "unraid", opId: "a", state: "reserved" }, { environmentId: "ionos", opId: "b", state: "skipped", outcome: "skipped", code: "agent.unavailable" }] };
function mount(status: FleetStatus, locale: "de" | "en-US" = "de") {
  const adapter = { ...createDisconnectedAdapter(), kind: "http" as const,
    getCurrentUser: vi.fn(async () => ({ id: "operator", isAdmin: true }) as never),
    listHosts: vi.fn(async () => hosts), getFleetUpdate: vi.fn(async () => status) };
  registerIdentityLifetime(adapter.subscribeChanges, { active: () => true, version: () => 0, listen: () => () => {} });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } }); cleanups.push(() => client.clear());
  render(<QueryClientProvider client={client}><AdapterContext.Provider value={adapter}><IntlProvider locale={locale} messages={catalogs[locale]}><FleetUpdateOverlay /></IntlProvider></AdapterContext.Provider></QueryClientProvider>);
  return adapter;
}
const rows = () => within(screen.getByRole("list", { name: catalogs.de.settings.updates.fleet.targets })).getAllByRole("listitem").map(row => [row.textContent, row.getAttribute("data-state"), (row.querySelector("i") as HTMLElement | null)?.style.background ?? ""]);

it("shows the followed update full-screen with each host's colour, version change and state, and lets it run in the background", async () => {
  followFleet("fleet"); mount(running);
  const t = catalogs.de.settings.updates.fleet;
  expect(await screen.findByRole("heading", { name: "Agenten werden auf 1.1.0 aktualisiert" }) !== null).toBe(true);
  await waitFor(() => expect(rows()).toEqual([
    [`HubHub${catalogs.de.runMessages.fleet.settled} · ${catalogs.de.runMessages.selfUpdate.healthy}`, "settled", "rgb(1, 1, 1)"],
    [`Unraid1.0.0→1.1.0${catalogs.de.runMessages.fleet.reserved}`, "reserved", "rgb(2, 2, 2)"],
    [`Ionos${catalogs.de.runMessages.fleet.skipped}${catalogs.de.images.errors["agent_unavailable" as keyof typeof catalogs.de.images.errors] ?? ""}`, "skipped", "rgb(3, 3, 3)"],
  ]));
  await userEvent.click(screen.getByRole("button", { name: t.background }));
  expect(screen.queryByRole("dialog") !== null).toBe(false);
});
it("ends with the outcome and a Done button", async () => {
  followFleet("fleet"); mount({ ...running, active: false, phase: "settled", outcome: "partial", agents: [{ environmentId: "unraid", opId: "a", state: "settled", outcome: "healthy" }] }, "en-US");
  expect(await screen.findByRole("heading", { name: catalogs["en-US"].runMessages.fleet.partial }) !== null).toBe(true);
  await userEvent.click(screen.getByRole("button", { name: catalogs["en-US"].settings.updates.fleet.finish }));
  expect(screen.queryByRole("dialog") !== null).toBe(false);
});
it("stays hidden for an update this tab did not start, and during the hub phase", async () => {
  followFleet("other"); const a = mount(running);
  await waitFor(() => expect(a.getFleetUpdate).toHaveBeenCalled()); await act(async () => {});
  expect(screen.queryByRole("dialog") !== null).toBe(false);
  cleanup(); followFleet("fleet"); const b = mount({ ...running, phase: "hub" });
  await waitFor(() => expect(b.getFleetUpdate).toHaveBeenCalled()); await act(async () => {});
  expect(screen.queryByRole("dialog") !== null).toBe(false);
});
