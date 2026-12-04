// Source: docklet-next/web/src/features/networks/topology-layout.ts
// Revision: 1327385ee73f08128877d9b7de9c6025b7acff16
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Layout filter for cleanly stopped containers.

import { describe, expect, it } from "vitest";

import { HOSTS } from "@/data/demo/fixtures/hosts";
import type { ContainerInfo, Host, Topology } from "@/domain/model";

import { layoutHost } from "./topology-layout";

const host = HOSTS[0] as Host;
const c = (id: string, state: ContainerInfo["state"], condition?: ContainerInfo["condition"]) => ({ id, name: id, hostId: host.id, state, health: "none", origin: "compose", condition }) as unknown as ContainerInfo;
const containers = [
  c("run", "running"),
  c("stop", "stopped"),
  c("crash", "stopped", { containerId: "crash", condition: "down" } as ContainerInfo["condition"]),
  c("alone", "stopped"),
];
const topology: Topology = {
  networks: [{ id: "n1", name: "app", hostId: host.id, driver: "bridge", internal: false } as Topology["networks"][number]],
  attachments: ["run", "stop", "crash"].map((id) => ({ containerId: id, networkId: "n1" })) as Topology["attachments"],
  dependencies: [{ from: "run", to: "stop" }, { from: "crash", to: "run" }] as Topology["dependencies"],
};
const ids = (l: ReturnType<typeof layoutHost>) => l.nodes.filter((n) => n.type === "container").map((n) => n.id).toSorted();

describe("topology without stopped containers", () => {
  it("leaves out cleanly stopped containers with their edges but keeps failed ones and counts what it hid", () => {
    const all = layoutHost({ topology, containers, host, expanded: new Set(["n1"]) });
    const hidden = layoutHost({ topology, containers, host, expanded: new Set(["n1"]), hideStopped: true });
    expect([ids(all), all.stats.stopped]).toEqual([["alone", "crash", "run", "stop"], 0]);
    expect([ids(hidden), hidden.stats.stopped, hidden.stats.containers]).toEqual([["crash", "run"], 2, 2]);
    expect([hidden.memberships.map((m) => m.containerId).toSorted(), hidden.dependencies.map((d) => `${d.from}>${d.to}`), hidden.nodes.some((n) => n.id === "lane-isolated")]).toEqual([["crash", "run"], ["crash>run"], false]);
  });

  it("keeps the named container even while stopped ones are hidden", () => {
    const kept = layoutHost({ topology, containers, host, expanded: new Set(["n1"]), hideStopped: true, keep: "stop" });
    expect([ids(kept), kept.stats.stopped, kept.dependencies.length]).toEqual([["crash", "run", "stop"], 1, 2]);
  });
});
