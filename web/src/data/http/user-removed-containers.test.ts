// Source: docklet-next/backend/internal/project/children/details/service.go
// Revision: e6f36544dbf6566109e4daeb4f6bebd6cc752f7c
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original coverage: the runtime detail marks services without a container as removed for assigned users.

import { expect, it } from "vitest";
import { createUserInventory } from "./user-inventory";
import { resourceFixture } from "./resources.test-support";

// Shape of the hub runtime detail: a configured service without a container is "stopped" with no containerId.
const runtime = (services: unknown[]) => ({ success: true, data: { id: "project", name: "app", path: "/srv/app", status: "stopped", serviceCount: services.length, runningCount: 0, runtimeServices: services } });

it.each([
  ["a kept container", { name: "web", image: "nginx:1.27", status: "stopped", containerId: "kept" }, false],
  ["a removed container", { name: "web", image: "nginx:1.27", status: "stopped" }, true],
])("an assigned stack detail with %s reports containersRemoved accordingly", async (_name, service, removed) => {
  const f = resourceFixture();
  const hosts = await f.adapter.listHosts();
  const principal = () => ({ id: "u", username: "user", requiresPasswordChange: false, isAdmin: false, locale: null, assignments: [{ environmentId: "second", projectId: "project", level: "restricted" }] }) as never;
  const user = createUserInventory("/api", f.fetcher as typeof fetch, async () => hosts, principal, () => undefined, async () => new Map());
  const original = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input) => new URL(String(input), "https://hub.example.com").pathname === "/api/environments/second/projects/project/runtime"
    ? new Response(JSON.stringify(runtime([service])), { headers: { "Content-Type": "application/json", "X-Docklet-Observed-At": "2026-10-17T12:00:00Z" } })
    : original(input));
  const stack = await user.getStack("second~project");
  expect(stack.services.map((s) => [s.name, !!s.containersRemoved, s.buildOnly === true])).toEqual([["web", removed, false]]);
});
