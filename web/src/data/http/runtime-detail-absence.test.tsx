// Source: docklet-next/issues/767
// Revision: b656aeaa49f45459966e49b79117c4acbc0fa744
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original coverage: assigned users read confirmed container absence from the hub's own runtime detail bytes.

import { screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { ServicesCard } from "@/features/stacks/detail/ServicesCard";
import { StackHeader } from "@/features/stacks/detail/StackHeader";
import type { StackDetail } from "@/domain/model";
import { renderStackDetail } from "@/data/message-code";
import { renderWithApp } from "@/test/render";
import { createUserInventory } from "./user-inventory";
import { resourceFixture } from "./resources.test-support";
import produced from "./testdata/runtime-detail-absence.json";

// testdata/runtime-detail-absence.json is written by the hub producer test
// (backend/internal/project/runtime_detail_absence_test.go, UPDATE_WEB_FIXTURES=1).
async function assignedStack(detail: unknown) {
  const f = resourceFixture();
  const hosts = await f.adapter.listHosts();
  const principal = () => ({ id: "u", username: "user", requiresPasswordChange: false, isAdmin: false, locale: null, assignments: [{ environmentId: "second", projectId: "example-project", level: "restricted" }] }) as never;
  const user = createUserInventory("/api", f.fetcher as typeof fetch, async () => hosts, principal, () => undefined, async () => new Map());
  const original = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input) => new URL(String(input), "https://hub.example.com").pathname === "/api/environments/second/projects/example-project/runtime"
    ? new Response(JSON.stringify({ success: true, data: detail }), { headers: { "Content-Type": "application/json", "X-Docklet-Observed-At": "2026-10-17T12:00:00Z" } })
    : original(input));
  return { stack: renderStackDetail(await user.getStack("second~example-project"), "de") as StackDetail, adapter: f.adapter };
}

it("shows a stack shut down with `down` as removed: no logs links and no further shutdown offer", async () => {
  const { stack, adapter } = await assignedStack(produced.removed);
  expect(stack.services.map((s) => [s.name, !!s.containersRemoved])).toEqual([["app", true], ["db", true]]);
  renderWithApp(<><StackHeader stack={stack} host={undefined} /><ServicesCard stack={stack} host={undefined} /></>, adapter);
  await screen.findAllByText("Container entfernt");
  expect(screen.queryByRole("link", { name: "app" }) === null).toBe(true);
  expect(screen.queryByRole("button", { name: "Herunterfahren (Container entfernen)" }) === null).toBe(true);
});

it("keeps logs and the shutdown offer for a service whose container may still run under the old Compose name", async () => {
  const { stack, adapter } = await assignedStack(produced.retained);
  expect(stack.services.map((s) => [s.name, !!s.containersRemoved])).toEqual([["app", false], ["db", true]]);
  renderWithApp(<><StackHeader stack={stack} host={undefined} /><ServicesCard stack={stack} host={undefined} /></>, adapter);
  expect((await screen.findByRole("link", { name: "app" })).getAttribute("href")).toContain("service=app");
  expect(screen.queryByRole("link", { name: "db" }) === null).toBe(true);
  expect((await screen.findByRole("button", { name: "Herunterfahren (Container entfernen)" })) !== null).toBe(true);
});
