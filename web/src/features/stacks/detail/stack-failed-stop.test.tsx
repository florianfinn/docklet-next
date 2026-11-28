// Source: docklet-next/docs/design/runtime-history.md
// Revision: ea5e110bae26c1195197de1f9b3f2c36aea20fa4
// Retrieved: 2026-11-28
// License: Apache-2.0
// Deviations: Original coverage: stopping a stack with a failed member acknowledges it as stopped.

import { screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { renderStackDetail } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import type { RuntimeCondition, Service } from "@/domain/model";
import { renderWithApp } from "@/test/render";
import { StackHeader } from "./StackHeader";

const down = (containerId: string): RuntimeCondition => ({ containerId, condition: "down", reason: "exit", exitCode: 1, sampledAt: "2026-01-01T00:00:00Z" });

it.each([
  ["failed", (s: Service): Service => ({ ...s, state: "stopped", condition: down(s.containerId ?? "x") }), true],
  ["cleanly stopped", (s: Service): Service => ({ ...s, state: "stopped", condition: undefined }), false],
])("a %s stack offers stop next to start", async (_name, member, offered) => {
  const adapter = createDemoAdapter();
  const stack = renderStackDetail(await adapter.getStack("media"), "de");
  renderWithApp(<StackHeader stack={{ ...stack, services: stack.services.map(member) }} host={undefined} />, adapter);
  expect(screen.getByRole("button", { name: "Starten" }) !== null).toBe(true);
  expect(screen.queryByRole("button", { name: "Stoppen" }) !== null).toBe(offered);
});
