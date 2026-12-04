// Source: docklet-next/web/src/features/stacks/detail/StackHeader.tsx
// Revision: 08ae8351a8b22d8da22ade76786bf55d89b9f8b4
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original coverage: a binding block keeps Pull & Redeploy as the primary action. Mocks the refusal reason hook.

import { screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderStackDetail } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import type { Service, StackDetail } from "@/domain/model";
import { renderWithApp } from "@/test/render";
import { StackHeader } from "./StackHeader";

vi.mock("@/shared/components/updates/stack-binding-notice", () => ({
  useStackUpdateBlock: () => ({ checking: false, reason: () => "Update nicht angeboten: example" }),
  StackBindingNotice: () => null,
}));

const pending = (s: Service): Service => ({ ...s, update: { state: "version", current: s.image, latest: { ...s.image, tag: "2.0.0", version: "2.0.0" }, level: "major", checkedAt: "2026-01-01T00:00:00Z", registry: "Docker Hub" } });

it("keeps Pull & Redeploy primary when the update binding blocks installing", async () => {
  const adapter = createDemoAdapter();
  const stack = renderStackDetail(await adapter.getStack("media"), "de");
  renderWithApp(<StackHeader stack={{ ...stack, services: stack.services.map(pending) } as StackDetail} host={undefined} />, adapter);
  const redeploy = await screen.findByRole("button", { name: /Pull & Redeploy/ });
  expect(redeploy.getAttribute("data-variant")).toBe("default");
  expect(screen.queryByRole("button", { name: /Updates installieren/ }) === null).toBe(true);
});
