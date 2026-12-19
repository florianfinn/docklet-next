// Source: docklet-next/docs/design/stack-authoring.md
// Revision: b0f06b6a169842c03597bbb9a7c177ef75d4eea1
// Retrieved: 2026-10-21
// License: Apache-2.0
// Deviations: Original regression for the existing-stack editor content found in M7 practical acceptance (#137). M64 #533: drift-unavailable detail on the stack detail.

import { expect, it } from "vitest";
import { resourceFixture } from "./resources.test-support";
import type { ProjectRow } from "./inventory-mapping";

it("loads compose.yaml and .env of an existing stack from the compose read", async () => {
  const f = resourceFixture();
  const stack = await f.adapter.getStack("first~project");
  expect(stack.compose).toBe("services:\n  web:\n    image: example:1.0.0\n");
  expect(stack.env).toBe("TZ=UTC\n");
  const paths = f.fetcher.mock.calls.map(([url]) => new URL(String(url), "https://hub.example.com").pathname);
  expect(paths.includes("/api/environments/first/projects/project/compose")).toBe(true);
});

it("keeps the retained stack detail but marks files unavailable when the compose read fails", async () => {
  const f = resourceFixture();
  f.state.filesDown = true;
  f.state.reason = "agent.unavailable";
  const stack = await f.adapter.getStack("first~project");
  expect(stack.filesUnavailable).toBe(true);
  expect(stack.compose).toBe("");
  expect(stack.inventory?.stale).toBe(true);
});

// M64 A1: the stack page reads the detail, which omits stored checks; the drift-unavailable
// digest the list row carries must survive, or the drift dialog can never open there.
it("keeps the list row's drift-unavailable detail on the stack detail", async () => {
  const f = resourceFixture();
  const digest = "a".repeat(64);
  f.state.listUpdateInfo = { status: "has_update", hasUpdate: false, imageCount: 1, checkedImageCount: 1, imagesWithUpdates: 0, imagesNotPulled: 0, errorCount: 0, lastCheckedAt: "2026-12-19T10:00:00Z", driftUnavailable: { reason: "baseline", digest } } as ProjectRow["updateInfo"];
  const stack = await f.adapter.getStack("first~project");
  expect(stack.driftUnavailable?.digest).toBe(digest);
  expect(stack.driftUnavailable?.reason).toBe("baseline");
});
