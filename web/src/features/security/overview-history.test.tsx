// Source: docklet-next/docs/design/vulnerability-scanning.md
// Revision: 6e397e20b140d220d9306dc97d71f52731964f26
// Retrieved: 2026-10-27
// License: Apache-2.0
// Deviations: Original history chart label regression for issue #262.

import type { ReactNode } from "react";
import { fireEvent, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderWithApp } from "@/test/render";
import { securityFixture } from "@/data/http/vulnerabilities.test-support";
import { OverviewTab } from "./SecurityTabs";

// Inspect the labels passed to the chart renderer without relying on SVG layout in happy-dom.
vi.mock("@/shared/ui/chart", async (original) => ({ ...await original<typeof import("@/shared/ui/chart")>(), ChartContainer: ({ children }: { children: ReactNode }) => <div>{children}</div> }));
vi.mock("recharts", async (original) => ({ ...await original<typeof import("recharts")>(), BarChart: ({ data }: { data: { when: string }[] }) => <div data-testid="chart-labels">{data.map((r) => r.when).join("; ")}</div> }));

const dates = (list: HTMLElement) => within(list).getAllByRole("button").map((b) => b.getAttribute("aria-label")!);

it("resolves host names in both history chart labels and the history list", async () => {
  const f = securityFixture(); f.state.hostNames.first = "Worker Alpha"; f.state.hostNames.second = "Worker Beta";
  const data = await f.adapter.getSecurity(), hosts = await f.adapter.listHosts();
  renderWithApp(<OverviewTab {...data} stacks={[]} hosts={new Map(hosts.map((h) => [h.id, h]))} animate={false} onFocus={vi.fn()} />, f.adapter);
  const labels = screen.getByTestId("chart-labels").textContent!;
  expect(labels).toContain("Worker Alpha"); expect(labels).toContain("Worker Beta");
  expect(labels).not.toContain("first"); expect(labels).not.toContain("second");
  const days = screen.getByRole("list", { name: "Scan-Verlauf" });
  for (const day of within(days).getAllByRole("button")) {
    fireEvent.click(day);
    const pinned = screen.getByRole("dialog", { name: day.getAttribute("aria-label")! }).textContent!;
    expect(pinned).not.toMatch(/\b(first|second)\b/);
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
  }
});

it("lists scan days newest first and pins one day's runs with their hosts", async () => {
  const f = securityFixture(); f.state.hostNames.first = "Worker Alpha"; f.state.hostNames.second = "Worker Beta";
  const data = await f.adapter.getSecurity(), hosts = await f.adapter.listHosts();
  const at = (day: number, hour: number) => new Date(2026, 11, day, hour).toISOString();
  const history = [
    { hostId: "first", at: at(5, 9), trigger: "scheduled" as const, status: "completed" as const, counts: { low: 0, medium: 0, high: 0, critical: 0 } },
    { hostId: "second", at: at(7, 9), trigger: "manual" as const, status: "completed" as const, counts: { low: 0, medium: 0, high: 0, critical: 0 } },
    { hostId: "first", at: at(7, 8), trigger: "manual" as const, status: "partial" as const, counts: { low: 0, medium: 0, high: 0, critical: 0 } },
  ];
  renderWithApp(<OverviewTab {...data} history={history} stacks={[]} hosts={new Map(hosts.map((h) => [h.id, h]))} animate={false} onFocus={vi.fn()} />, f.adapter);
  expect(dates(screen.getByRole("list", { name: "Scan-Verlauf" }))).toEqual(["07.12.: 2 Scans", "05.12.: 1 Scan"]);
  fireEvent.click(screen.getByRole("button", { name: "07.12.: 2 Scans" }));
  const rows = within(screen.getByRole("dialog", { name: "07.12.: 2 Scans" })).getAllByRole("listitem").map((li) => li.textContent);
  expect(rows).toEqual([expect.stringMatching(/^08:00 · Worker Alpha · .+ ▲$/), expect.stringMatching(/^09:00 · Worker Beta · .+ ▲$/)]);
});

it("groups runs by the browser's local day, not the UTC date", async () => {
  const zone = process.env.TZ;
  process.env.TZ = "Europe/Berlin";
  try {
    const f = securityFixture();
    const data = await f.adapter.getSecurity(), hosts = await f.adapter.listHosts();
    // 23:30 UTC on 6 December is 00:30 on 7 December in Berlin.
    const history = ["2026-12-06T23:30:00Z", "2026-12-07T08:00:00Z"].map((at) => ({ hostId: "first", at, trigger: "scheduled" as const, status: "completed" as const, counts: { low: 0, medium: 0, high: 0, critical: 0 } }));
    renderWithApp(<OverviewTab {...data} history={history} stacks={[]} hosts={new Map(hosts.map((h) => [h.id, h]))} animate={false} onFocus={vi.fn()} />, f.adapter);
    expect(dates(screen.getByRole("list", { name: "Scan-Verlauf" }))).toEqual(["07.12.: 2 Scans"]);
  } finally {
    process.env.TZ = zone;
  }
});

it("bounds the hover preview and scrolls the pinned day list", async () => {
  const f = securityFixture();
  const data = await f.adapter.getSecurity(), hosts = await f.adapter.listHosts();
  const history = Array.from({ length: 12 }, (_, i) => ({ hostId: "first", at: new Date(2026, 11, 7, 8, i).toISOString(), trigger: "scheduled" as const, status: "completed" as const, counts: { low: 0, medium: 0, high: 0, critical: 0 } }));
  renderWithApp(<OverviewTab {...data} history={history} stacks={[]} hosts={new Map(hosts.map((h) => [h.id, h]))} animate={false} onFocus={vi.fn()} />, f.adapter);
  const day = screen.getByRole("button", { name: "07.12.: 12 Scans" });
  fireEvent.focus(day);
  const preview = await screen.findByRole("tooltip");
  expect(preview.textContent).toContain("+4 weitere");
  fireEvent.click(day);
  const pinned = within(screen.getByRole("dialog", { name: "07.12.: 12 Scans" })).getByRole("list");
  expect(within(pinned).getAllByRole("listitem")).toHaveLength(12);
  expect(pinned.tabIndex === 0 && pinned.className.includes("overflow-y-auto")).toBe(true);
});
