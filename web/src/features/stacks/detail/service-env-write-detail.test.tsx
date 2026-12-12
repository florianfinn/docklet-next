// Source: docklet-next/issues/840
// Revision: 7630d0acee9ed5e093fbcc9ee3ee8e81fcaa0b44
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 coverage: the service update detail offers the env-write opt-in. Mocks the eligibility hooks.

import { fireEvent, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderStackDetail } from "@/data/message-code";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import type { Service, StackDetail } from "@/domain/model";
import { renderWithApp } from "@/test/render";
import { ServicesCard } from "./ServicesCard";

const bound = { scope: "service", service: "app", reason: "variable-reference", variable: "APP_TAG", shape: "tag", path: ".env" } as const;
vi.mock("@/shared/components/updates/stack-binding-notice", () => ({
  useStackUpdateBlock: () => ({ checking: false, reason: (selection: string) => selection === "app" ? "Update verfügbar: 1.1.0. Setze APP_TAG in .env auf 1.1.0." : undefined, manual: () => undefined }),
  useStackEligibility: () => ({ bindings: [bound], checking: false }),
}));

const pending = (s: Service): Service => ({ ...s, name: "app", update: { state: "version", current: s.image, latest: { ...s.image, tag: "1.1.0", version: "1.1.0" }, level: "minor", checkedAt: "2026-01-01T00:00:00Z", registry: "Docker Hub" } });

it("offers the env-write opt-in inside the refused service's update detail", async () => {
  const demo = createDemoAdapter();
  const adapter = { ...demo, kind: "http" as const };
  const stack = renderStackDetail(await demo.getStack("media"), "de");
  const detail = { ...stack, compose: "services:\n  app:\n    image: registry.example.com/app:${APP_TAG}\n", services: [pending(stack.services[0]!)] } as StackDetail;
  renderWithApp(<ServicesCard stack={detail} host={undefined} />, adapter);
  const trigger = await screen.findByRole("button", { name: /Update-Status für app/ });
  fireEvent.keyDown(trigger, { key: "Enter" });
  expect((await screen.findByText(/Setze APP_TAG in .env auf 1.1.0/)) !== null).toBe(true);
  expect((await screen.findByRole("button", { name: /Docklet darf APP_TAG in .env aktualisieren/ })) !== null).toBe(true);
});
