// Source: docklet-next/issues/883
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 real aggregate inventory regression coverage.

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { resourceFixture } from "@/data/http/resources.test-support";
import { useQueryClient } from "@tanstack/react-query";
import { queryKeys } from "@/data/query-keys";
import { useContainers } from "@/data/queries";
import { renderWithApp } from "@/test/render";
import DisruptionsPage from "./DisruptionsPage";
import type { HistoryBucket } from "@/domain/history";
const bucket: HistoryBucket = { start: "2026-01-02T03:00:00Z", end: "2026-01-02T03:15:00Z", state: "down", minutes: { running: 0, down: 1, unhealthy: 0, stopped: 0 } };
afterEach(() => setAppLocale("de"));
function setup(mode: "rows" | "empty" | "failure" | "stale" | "offline" | "standby") {
  setAppLocale("en-US");
  const f = resourceFixture(); f.state.dynamicObservation = true;
  const original = f.fetcher.getMockImplementation()!;
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  f.fetcher.mockImplementation(async input => {
    const path = new URL(String(input), "https://hub.example.com").pathname;
    if (path === "/api/environments" && mode === "offline") {
      const response = await original(input); const body = await response.json();
      body.data = body.data.map((h: { id: string }) => ({ ...h, connected: false, status: "offline" }));
      return new Response(JSON.stringify(body), { headers: response.headers });
    }
    if (!path.includes("/environments/second/")) return original(input);
    await held;
    if (mode === "failure") return new Response(JSON.stringify({ success: false, code: "docker.error" }), { status: 500, headers: { "content-type": "application/json" } });
    const response = await original(input);
    if (mode === "empty" || mode === "standby") {
      if (/\/(containers|projects)$/.test(path)) { const body = await response.json(); return new Response(JSON.stringify({ ...body, data: [], pagination: { totalItems: 0 } }), { headers: response.headers }); }
    }
    if (mode === "stale") response.headers.set("X-Docklet-Host-Reason", "inventory.read-error");
    return response;
  });
  const adapter = { ...f.adapter, getHostContainerHistory: async (hostId: string) => ({ hostId, range: "24h" as const, truncated: false, containers: [{ name: "web", buckets: [bucket] }] }), readLogs: vi.fn(async () => ({ reason: "end" as const, lines: 0, bytes: 0 })) };
  if (mode === "offline") { f.state.status = "offline"; f.state.noSnapshot = true; }
  if (mode === "standby") f.state.status = "standby";
  function Settled() { const q = useContainers(), client = useQueryClient(); return <><output data-testid="inventory-fetch">{q.fetchStatus}</output><button onClick={() => client.getQueryCache().find({ queryKey: queryKeys.containers, exact: true })?.setState({ status: "error", error: new Error("read unavailable") })}>Reject inventory</button></>; }
  renderWithApp(<><DisruptionsPage /><Settled /></>, adapter);
  return { release, adapter };
}
it.each(["rows", "empty", "failure", "stale", "offline", "standby"] as const)("B3.1/B3.2 host inventory %s follows actual aggregate answers", async mode => {
  const { release, adapter } = setup(mode);
  const buttons = await screen.findAllByRole("button", { name: /web: Down/ });
  await userEvent.click(buttons[0]!);
  const combined = within(screen.getByRole("region", { name: "Combined logs" }));
  if (mode !== "offline") await combined.findByText("Host inventory still loading");
  else await combined.findAllByText("Host inventory unavailable, container unknown");
  expect(combined.queryByText("Container no longer exists") === null).toBe(true);
  await act(async () => { release(); });
  await waitFor(() => expect(screen.getByTestId("inventory-fetch").textContent).toBe("idle"));
  if (mode === "rows") {
    expect(adapter.readLogs.mock.calls.length).toBe(2);
    expect((await screen.findAllByRole("link", { name: "web" })).length).toBe(2);
  } else if (mode === "empty" || mode === "standby") expect(combined.getByText("Container no longer exists").textContent).toBe("Container no longer exists");
  else expect(combined.queryAllByText("Host inventory unavailable, container unknown").length).toBeGreaterThan(0);
});

it("B3.1 a failed whole read cannot prove absence from retained cache rows", async () => {
  const { release } = setup("empty");
  const buttons = await screen.findAllByRole("button", { name: /web: Down/ });
  await userEvent.click(buttons[0]!);
  await act(async () => { release(); });
  const combined = within(screen.getByRole("region", { name: "Combined logs" }));
  await combined.findByText("Container no longer exists");
  await userEvent.click(screen.getByRole("button", { name: "Reject inventory" }));
  expect(combined.queryByText("Container no longer exists") === null).toBe(true);
  expect(combined.getByText("Host inventory unavailable, container unknown").textContent).toBe("Host inventory unavailable, container unknown");
});
