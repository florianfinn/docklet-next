// Source: docklet-next/issues/860
// Revision: 43d73315a471f4b84b8495dc3264e2192eea3bf5
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 break-map tests B3.1–B3.5: crashed containers in the headline and Problems, as the ring reads them.

import { screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { HOSTS } from "@/data/demo/fixtures/hosts";
import type { ActionRun, ContainerInfo, Host } from "@/domain/model";
import { renderWithApp } from "@/test/render";

import { attentionItems } from "./attention";
import DashboardPage from "./DashboardPage";
import { problemCounts } from "./fleet-status";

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
    const stopped = crashed("a", h.id, { condition: undefined });
    const stale = crashed("b", h.id, { condition: { containerId: "old-b", condition: "down", reason: "exit", exitCode: 1, sampledAt: "2026-11-24T00:00:00Z" } });
    expect(runtime(build([h], [stopped, stale]))).toEqual([]);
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
});
