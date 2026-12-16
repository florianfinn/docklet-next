// Source: docklet-next/issues/860
// Revision: 43d73315a471f4b84b8495dc3264e2192eea3bf5
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 break-map tests B3.1–B3.5: crashed containers in the headline and Problems, as the ring reads them.

import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach } from "vitest";
import { describe, expect, it } from "vitest";

import { catalogs } from "@/app/i18n/catalog";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { HOSTS } from "@/data/demo/fixtures/hosts";
import type { ActionRun, ContainerInfo, Host } from "@/domain/model";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { renderWithApp } from "@/test/render";

afterEach(() => { preferencesStore.reset(); localStorage.clear(); });

import { attentionItems } from "./attention";
import DashboardPage from "./DashboardPage";
import { AttentionWidget } from "./widgets/AttentionWidget";
import { AppsWidget } from "./widgets/SmallWidgets";
import { FleetRing } from "./FleetRing";
import { hrefOf } from "./fleet-segments";
import { fleetUnits, problemCounts } from "./fleet-status";

const host = (over: Partial<Host> = {}) => ({ ...HOSTS.find((h) => h.status === "online")!, ...over }) as Host;
function crashed(id: string, hostId: string, over: Partial<ContainerInfo> = {}): ContainerInfo {
  const base = { id, name: `app-${id}`, hostId, origin: "standalone", image: { repository: "example/app", tag: "1" }, state: "stopped", health: "none", ports: [], networks: [], mounts: [], env: {}, restartPolicy: "", memLimitMb: 0, update: { state: "unchecked", current: { repository: "example/app", tag: "1" } } } as unknown as ContainerInfo;
  return { ...base, condition: { containerId: id, condition: "down", reason: "exit", exitCode: 1, sampledAt: "2026-11-24T00:00:00Z" }, ...over } as ContainerInfo;
}
const build = (hosts: Host[], containers: ContainerInfo[], runs: ActionRun[] = []) => attentionItems({ hosts, stacks: [], containers, runs, images: [], metrics: undefined, now: Date.parse("2026-11-24T12:00:00Z") });
const runtime = (items: ReturnType<typeof build>) => items.filter((i) => i.kind === "runtimeFailed").map((i) => i.containerId);

describe("crashed containers are problems the headline names (#860)", () => {
  it("counts a crashed container on a reachable host per container", () => {
    const h = host();
    const items = build([h], [crashed("a", h.id), crashed("b", h.id)]);
    expect(runtime(items)).toEqual(["a", "b"]);
    expect(problemCounts(items).runtimeFailed).toBe(2);
  });

  it("B3.1 not on a disconnected Edge host or a Direct agent whose inventory is unavailable", () => {
    const offline = host({ id: "edge", status: "offline" });
    const unavailable = host({ id: "direct", inventory: { stale: true, reason: "agent.unavailable" } });
    expect(runtime(build([offline, unavailable], [crashed("a", "edge"), crashed("b", "direct")]))).toEqual([]);
  });

  it("B3.2 not for an intentional stop or a condition of another incarnation", () => {
    const h = host();
    const stopped = crashed("a", h.id, { condition: { containerId: "a", condition: "stopped", reason: "stop-intent", sampledAt: "2026-11-24T00:00:00Z" } });
    const stale = crashed("b", h.id, { condition: { containerId: "old-b", condition: "down", reason: "exit", exitCode: 1, sampledAt: "2026-11-24T00:00:00Z" } });
    expect(runtime(build([h], [stopped, stale]))).toEqual([]);
  });

  it("B4.3 orphan Compose containers are counted with other ring members", () => {
    const h = host();
    expect(runtime(build([h], [crashed("orphan", h.id, { origin: "compose" }), crashed("run", h.id)]))).toEqual(["orphan", "run"]);
  });

  it("B3.4 a failed deploy and a crashed container of one stack count separately", () => {
    const h = host();
    const run = { id: "run-1", kind: "redeploy", status: "failed", stackId: `${h.id}~shop`, hostId: h.id, title: "Redeploy · shop", startedAt: "2026-11-24T11:00:00Z" } as unknown as ActionRun;
    const counts = problemCounts(build([h], [crashed("a", h.id, { stackId: `${h.id}~shop`, origin: "compose" })], [run]));
    expect([counts.failed, counts.runtimeFailed]).toEqual([1, 1]);
  });

  it("B3.5 leaves its inputs unchanged", () => {
    const h = host();
    const containers = Object.freeze([crashed("b", h.id), crashed("a", h.id)]) as unknown as ContainerInfo[];
    const hosts = Object.freeze([h]) as unknown as Host[];
    expect(() => build(hosts, containers)).not.toThrow();
    expect(containers.map((c) => c.id)).toEqual(["b", "a"]);
  });

  it("the headline names the crashed container the ring shows red", async () => {
    const adapter = createDemoAdapter();
    const list = adapter.listContainers.bind(adapter);
    let target = "";
    adapter.listContainers = async (...args) => (await list(...args)).map((c) => {
      if (target && c.id !== target || c.state !== "running" || c.stackId) return c;
      target = c.id;
      return { ...c, state: "stopped", condition: { containerId: c.id, condition: "down", reason: "exit", exitCode: 1, sampledAt: "2026-11-24T00:00:00Z" } };
    });
    renderWithApp(<DashboardPage />, adapter);
    const name = (await adapter.listContainers()).find((c) => c.id === target)!.name;
    await screen.findByRole("group", { name: /^Stackring:/ });
    const headline = () => document.querySelector('[data-slot="ops-verdict"] h2');
    await waitFor(() => expect(headline()?.textContent).toMatch(new RegExp(`Container ${name} auf .* ausgefallen`)));
    expect(headline()?.getAttribute("data-tone")).toBe("err");
  });

  async function crashDemo(pick: (c: ContainerInfo) => boolean, extra: Partial<ContainerInfo> = {}) {
    const adapter = createDemoAdapter();
    const list = adapter.listContainers.bind(adapter);
    let target = "";
    adapter.listContainers = async (...args) => (await list(...args)).map((c) => {
      if (target && c.id !== target || !pick(c)) return c;
      target = c.id;
      return { ...c, ...extra, state: "stopped", condition: { containerId: c.id, condition: "down", reason: "exit", exitCode: 1, sampledAt: "2026-11-24T00:00:00Z" } } as ContainerInfo;
    });
    const all = await adapter.listContainers();
    return { adapter, container: all.find((c) => c.id === target)! };
  }
  const headline = () => document.querySelector('[data-slot="ops-verdict"] h2');
  const problems = () => document.querySelector('[data-slot="problems-chip"]')?.textContent ?? "";

  it("B3.3 a crashed Unraid container on a host whose Unraid containers are hidden counts nowhere", async () => {
    const { adapter, container } = await crashDemo((c) => c.state === "running" && !c.stackId, { origin: "unraid" });
    preferencesStore.set((p) => ({ ...p, unraidHidden: [container.hostId] }));
    renderWithApp(<DashboardPage />, adapter);
    await screen.findByRole("group", { name: /^Stackring:/ });
    await waitFor(() => expect(problems()).toMatch(/\d/));
    expect(headline()?.textContent?.includes(container.name)).toBe(false);
    act(() => preferencesStore.set((p) => ({ ...p, unraidHidden: [] })));
    await waitFor(() => expect(headline()?.textContent).toContain(container.name));
  });

  it("R2–R4 the fleet figures keep totals, red units by cause and the hidden stopped count reachable", async () => {
    const { adapter } = await crashDemo((c) => c.state === "running" && !!c.stackId);
    renderWithApp(<DashboardPage />, adapter);
    await screen.findByRole("group", { name: /^Stackring:/ });
    fireEvent.click(screen.getByRole("switch", { name: "Gestoppte ausblenden" }));
    const trigger = screen.getByRole("button", { name: /Flottenzahlen/ });
    fireEvent.pointerDown(trigger); fireEvent.click(trigger);
    const facts = within(await screen.findByRole("tooltip"));
    expect([/Container laufen/, /^Rot: 1 Stack oder Gruppe mit ausgefallenem Container/, /gestoppte ausgeblendet/].map((text) => facts.queryByText(text) !== null)).toEqual([true, true, true]);
  });

  it("R8 Open on a crashed container goes to its detail page", async () => {
    const { adapter, container } = await crashDemo((c) => c.state === "running" && !c.stackId);
    const { router } = renderWithApp(<DashboardPage />, adapter);
    const row = await screen.findByText(new RegExp(`${container.name} ist ausgefallen`));
    fireEvent.click(within(row.closest("li")!).getByRole("button", { name: "Öffnen" }));
    await waitFor(() => expect(router.state.location.pathname).toBe(`/containers/${encodeURIComponent(container.id)}`));
  });

  it("R6 compact empty bodies only with the explicit view flag; other callers keep their layout", () => {
    const empty = (ui: React.ReactElement) => { const v = renderWithApp(ui); const found = !!document.querySelector("[data-widget-empty]"); v.unmount(); return found; };
    expect([empty(<AttentionWidget items={[]} hosts={new Map()} compact />), empty(<AttentionWidget items={[]} hosts={new Map()} />)]).toEqual([true, false]);
    expect([empty(<AppsWidget stacks={[]} hosts={new Map()} compact />), empty(<AppsWidget stacks={[]} hosts={new Map()} />)]).toEqual([true, false]);
  });
});

it("B4.3 draws orphan Compose crashes red and intentional stops grey, without duplicating stack members", () => {
  const h = host();
  const containers = [crashed("orphan", h.id, { origin: "compose" }), crashed("stopped", h.id, { origin: "compose", condition: undefined }), crashed("member", h.id, { origin: "compose", stackId: "stack" })];
  const units = fleetUnits([h], [], containers);
  expect(units.map((u) => [u.kind, u.origin, u.containers.map((c) => c.id)])).toEqual([["stack", undefined, ["member"]], ["group", "compose", ["orphan", "stopped"]]]);
  expect(problemCounts(build([h], containers)).runtimeFailed).toBe(2);
  expect(hrefOf(units[1]!)).toBe("/containers?origin=compose");
  expect(hrefOf({ ...units[1]!, containers: [containers[0]!] })).toBe("/containers?origin=compose");
  const view = renderWithApp(<FleetRing hosts={[h]} units={units} label="Ring" center={{ value: "0", caption: "running" }} />);
  expect(view.container.querySelectorAll('path[data-runtime="down"]').length).toBeGreaterThan(0);
  expect(view.container.querySelectorAll('path[data-part="stopped"]').length).toBeGreaterThan(0);
  expect(view.container.querySelector('[aria-label*="Compose ohne Stack"]') !== null).toBe(true);
});

it.each(["en-US", "de"] as const)("S3 R10 removes unused %s summary legend entries", (locale) => {
  expect(Object.hasOwn(catalogs[locale].dashboard.summary, "legend")).toBe(false);
});
