// Source: docklet-next/web/src/features/stacks/overview/stack-filters.ts
// Revision: 9f4a95fb1bd9eab7ebd7e751841530406f87ab70
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original coverage: stack load reads live metrics by the services' container ids.

import { expect, it } from "vitest";

import { HOSTS } from "@/data/demo/fixtures/hosts";
import { STACKS } from "@/data/demo/fixtures/stacks";
import type { MetricsSnapshot, Stack } from "@/domain/model";

import { filterStacks, sortStacks, stackContainerIds } from "./stack-filters";

const base = STACKS.find((s) => s.id === "media")!;
const hosts = new Map(HOSTS.map((h) => [h.id, h]));
const live = (id: string, containerIds: (string | undefined)[]): Stack => ({ ...base, id: `atlas~${id}`, name: id, services: containerIds.map((containerId, i) => ({ ...base.services[0]!, name: `svc${i}`, containerId })) });

// Live metrics are keyed by inventory container ids, not by stack and service names.
it("reads a stack's load from its services' container ids", () => {
  // Names sort the other way, so only the load can put "zulu" first.
  const quiet = live("alpha", ["atlas~c1"]), busy = live("zulu", ["atlas~c2", "atlas~c3", undefined]);
  expect(stackContainerIds(busy)).toEqual(["atlas~c2", "atlas~c3"]);
  const snapshot = { containers: { "atlas~c1": { cpu: 1, memMb: 10 }, "atlas~c2": { cpu: 3, memMb: 10 }, "atlas~c3": { cpu: 4, memMb: 10 } } } as unknown as MetricsSnapshot;
  expect(sortStacks([quiet, busy], hosts, { key: "load", dir: "desc" }, { snapshot, metric: "cpu" }).map((s) => s.name)).toEqual(["zulu", "alpha"]);
});

// #843: the Problems filter and the status sort agree with the partial badge.
it("lists a partially running stack under Problems and sorts it after unhealthy stacks", () => {
  const service = (state: Stack["services"][number]["state"], health: Stack["services"][number]["health"] = "none") => ({ ...base.services[0]!, state, health, condition: undefined });
  const partial: Stack = { ...base, id: "atlas~partial", name: "partial", busyActionId: undefined, reportedStatus: "partially running", services: [service("running"), service("stopped")] };
  const running: Stack = { ...base, id: "atlas~running", name: "running", busyActionId: undefined, reportedStatus: "running", services: [service("running")] };
  const unhealthy: Stack = { ...base, id: "atlas~unhealthy", name: "unhealthy", busyActionId: undefined, reportedStatus: "running", services: [service("running", "unhealthy")] };
  const filter = (status: "problem" | "running") => filterStacks([partial, running, unhealthy], hosts, { query: "", status, labels: [] }).map((s) => s.name);
  expect(filter("problem")).toEqual(["partial", "unhealthy"]);
  expect(filter("running")).toEqual(["running"]);
  expect(sortStacks([running, partial, unhealthy], hosts, { key: "status", dir: "asc" }).map((s) => s.name)).toEqual(["unhealthy", "partial", "running"]);
});
