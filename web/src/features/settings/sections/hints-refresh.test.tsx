// Source: docklet-next/issues/624
// Revision: 6dc802124ce20a9c53693493ca66a85d1820ef19
// Retrieved: 2026-11-25
// License: Apache-2.0
// Deviations: Original M41 coverage: version hints and restore points follow the reported agent version and a settled self-update.

import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { IntlProvider } from "use-intl";
import { MemoryRouter } from "react-router";
import { AdapterContext } from "@/data/use-adapter";
import { createDisconnectedAdapter } from "@/data/disconnected-adapter";
import type { DockletAdapter } from "@/data/adapter";
import { catalogs } from "@/app/i18n/catalog";
import type { SelfUpdateCheck } from "@/domain/self-update";
import type { SystemHints } from "@/domain/stack-updates";
import { selfUpdateQueryKey } from "@/shared/components/updates/use-self-update-check";
import { HostUpdateSettings } from "./LiveUpdatesSection";

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

const hints = (version: string): SystemHints => ({ hubVersion: "1.7.0", images: [
  { kind: "agent", reference: `ghcr.io/example/agent:${version}`, currentVersion: version, state: version === "1.7.0" ? "current" : "available", requiresHubUpdate: false, manualOnly: true },
] });
const check = (phase?: "helper-started" | "settled"): SelfUpdateCheck => ({ version: "1.5.0", eligibility: { state: "current", manual: [] }, ...(phase ? { operation: { opId: "op", runId: "run", phase, helperRunning: phase !== "settled", targetVersion: "1.7.0" } } : {}) } as SelfUpdateCheck);

// The self-update producer's current operation phase; a later read must not undo what a test set.
const operation: { phase?: "helper-started" | "settled" } = {};
afterEach(() => { operation.phase = undefined; });

function setup(getSystemImageHints: DockletAdapter["getSystemImageHints"], listHostRestorePoints: DockletAdapter["listHostRestorePoints"] = vi.fn(async () => [])) {
  const adapter: DockletAdapter = { ...createDisconnectedAdapter(), kind: "http", getCapability: vi.fn(async (operationId, resourceRef = { kind: "hub", id: "0" }) => ({ operationId, resourceRef, available: true })),
    getSelfUpdate: vi.fn(async () => check(operation.phase)), getSystemImageHints, listHostRestorePoints };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = (host: { identity: string; agentVersion: string }) => <QueryClientProvider client={client}><AdapterContext.Provider value={adapter}><IntlProvider locale="en-US" messages={catalogs["en-US"]}><MemoryRouter><HostUpdateSettings hostId="example-host" name="Example host" host={host} /></MemoryRouter></IntlProvider></AdapterContext.Provider></QueryClientProvider>;
  return { client, view };
}

it("reads the hints again when the host reports the updated agent version", async () => {
  let version = "1.5.0";
  const read = vi.fn(async () => hints(version));
  const { view } = setup(read);
  const { rerender } = render(view({ identity: "registration-1", agentVersion: "1.5.0" }));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
  version = "1.7.0";
  rerender(view({ identity: "registration-1", agentVersion: "1.7.0" }));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
});

it("reads the hints once more when an observed self-update settles at the same version", async () => {
  const read = vi.fn(async () => hints("1.5.0"));
  const points = vi.fn(async () => []);
  const { client, view } = setup(read, points);
  const host = { identity: "registration-1", agentVersion: "1.5.0" };
  render(view(host));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
  const key = selfUpdateQueryKey("example-host", host);
  act(() => { client.setQueryData(key, check("helper-started")); });
  await act(async () => { await Promise.resolve(); });
  expect(read).toHaveBeenCalledTimes(1);
  act(() => { client.setQueryData(key, check("settled")); });
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
  // A later identical answer is no new settlement.
  act(() => { client.setQueryData(key, check("settled")); });
  await act(async () => { await Promise.resolve(); });
  expect(read).toHaveBeenCalledTimes(2);
  expect(points).toHaveBeenCalledTimes(2);
});

it("clears a restore-point read error from the agent restart once the self-update settles", async () => {
  let down = true;
  const f = updateFixture();
  f.state.points = [];
  f.state.hold = (path) => down && path.endsWith("/restore-points") ? Promise.resolve(Response.json({ success: false, code: "agent.unavailable", error: "failed to proxy request through tunnel" }, { status: 502 })) : undefined;
  const points = vi.fn(() => f.adapter.listHostRestorePoints!("direct"));
  const { client, view } = setup(vi.fn(async () => hints("1.5.0")), points);
  const host = { identity: "registration-1", agentVersion: "1.5.0" };
  render(view(host));
  const key = selfUpdateQueryKey("example-host", host);
  operation.phase = "helper-started";
  act(() => { client.setQueryData(key, check("helper-started")); });
  await screen.findByRole("alert");
  down = false;
  operation.phase = "settled";
  act(() => { client.setQueryData(key, check("settled")); });
  await waitFor(() => expect(screen.queryByRole("alert") === null).toBe(true));
});

it("reads restore points again when the host reports the updated agent version", async () => {
  let down = true;
  const f = updateFixture();
  f.state.points = [];
  f.state.hold = (path) => down && path.endsWith("/restore-points") ? Promise.resolve(Response.json({ success: false, code: "agent.unavailable", error: "failed to proxy request through tunnel" }, { status: 502 })) : undefined;
  const points = vi.fn(() => f.adapter.listHostRestorePoints!("direct"));
  const { view } = setup(vi.fn(async () => hints("1.5.0")), points);
  const { rerender } = render(view({ identity: "registration-1", agentVersion: "1.5.0" }));
  await screen.findByRole("alert");
  down = false;
  rerender(view({ identity: "registration-1", agentVersion: "1.7.0" }));
  await waitFor(() => expect(screen.queryByRole("alert") === null).toBe(true));
});

it.each(["version-first", "settlement-first"])("deduplicates hints and restore-point recovery (%s)", async (order) => {
  const read = vi.fn(async () => hints("1.7.0")), points = vi.fn(async () => []);
  const { client, view } = setup(read, points);
  let host = { identity: "registration-1", agentVersion: "1.5.0" };
  const rendered = render(view(host));
  await waitFor(() => { expect(read).toHaveBeenCalledTimes(1); expect(points).toHaveBeenCalledTimes(1); });
  operation.phase = "helper-started";
  act(() => { client.setQueryData(selfUpdateQueryKey("example-host", host), check("helper-started")); });
  await act(async () => { await Promise.resolve(); });
  const version = async () => {
    host = { ...host, agentVersion: "1.7.0" };
    act(() => { client.setQueryData(selfUpdateQueryKey("example-host", host), check(operation.phase)); });
    rendered.rerender(view(host));
    await act(async () => { await Promise.resolve(); });
  };
  const settle = async () => {
    operation.phase = "settled";
    act(() => { client.setQueryData(selfUpdateQueryKey("example-host", host), check("settled")); });
    await act(async () => { await Promise.resolve(); });
  };
  await (order === "version-first" ? version() : settle());
  await waitFor(() => { expect(read).toHaveBeenCalledTimes(2); expect(points).toHaveBeenCalledTimes(2); });
  await (order === "version-first" ? settle() : version());
  await screen.findByText(catalogs["en-US"].runMessages.selfUpdate.settled);
  await waitFor(() => expect(client.isFetching()).toBe(0));
  expect(read).toHaveBeenCalledTimes(2);
  expect(points).toHaveBeenCalledTimes(2);
  // The next operation at the same version still gets its own recovery read.
  operation.phase = "helper-started";
  act(() => { client.setQueryData(selfUpdateQueryKey("example-host", host), check("helper-started")); });
  await screen.findByText(catalogs["en-US"].runMessages.selfUpdate["helper-started"]);
  await settle();
  await waitFor(() => { expect(read).toHaveBeenCalledTimes(3); expect(points).toHaveBeenCalledTimes(3); });
});

it("recovers each new operation even when two same-version settlements arrive consecutively", async () => {
  const read = vi.fn(async () => hints("1.5.0")), points = vi.fn(async () => []);
  const {client, view} = setup(read, points);
  const host = {identity: "registration-1", agentVersion: "1.5.0"};
  const rendered = render(view(host));
  await waitFor(() => expect(points).toHaveBeenCalledTimes(1));
  const key = selfUpdateQueryKey("example-host", host);
  const publish = async (opId: string, phase: "helper-started" | "settled") => {
    const data = check(phase); data.operation!.opId = opId;
    await act(async () => { client.setQueryData(key, data); });
    rendered.rerender(view(host));
    await waitFor(() => expect(client.isFetching()).toBe(0));
  };
  await publish("op-a", "helper-started");
  await publish("op-a", "settled");
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
  await publish("op-b", "settled");
  expect(read).toHaveBeenCalledTimes(3); expect(points).toHaveBeenCalledTimes(3);
  await publish("op-b", "settled");
  expect(read).toHaveBeenCalledTimes(3); expect(points).toHaveBeenCalledTimes(3);
});
