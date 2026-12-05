// Source: docklet-next/docs/design/updates-ui.md
// Revision: 9f4a95fb1bd9eab7ebd7e751841530406f87ab70
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original coverage: scheduled stack policies of the hosts map to inventory stack ids.

import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useQueryClient } from "@tanstack/react-query";
import { expect, it } from "vitest";

import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { HOSTS } from "@/data/demo/fixtures/hosts";
import { STACKS } from "@/data/demo/fixtures/stacks";
import type { StackUpdatePolicy } from "@/domain/stack-updates";
import { renderWithApp } from "@/test/render";

import { useAutoUpdateSchedules } from "./use-auto-update-schedules";

const policy = (targetId: string, over: Partial<StackUpdatePolicy>): StackUpdatePolicy => ({ mode: "check", revision: 1, environmentId: "atlas", registrationId: "r", targetKind: "stack", targetName: targetId, targetMissing: false, targetId, targetIdentity: "", jobId: "", stale: false, candidates: [], ...over });

function Probe() {
  const map = useAutoUpdateSchedules(STACKS, HOSTS);
  const client = useQueryClient();
  return <>
    <output>{JSON.stringify([...map])}</output>
    <button onClick={() => void client.refetchQueries({ queryKey: ["stack", "auto-update-schedules"] }).catch(() => undefined)}>refetch</button>
  </>;
}

// The hub keeps stack policies apart from the inventory: only scheduled stack policies of online hosts count, keyed by inventory id.
it("maps the hosts' scheduled stack policies to stack ids", async () => {
  const adapter = createDemoAdapter();
  adapter.getCapability = async () => ({ available: true }) as Awaited<ReturnType<typeof adapter.getCapability>>;
  adapter.listUpdatePolicies = async (host) => host === "atlas"
    ? [policy("media", { mode: "scheduled", window: { kind: "weekly", day: 1, time: "03:30" } }), policy("home", {}), policy("web", { targetKind: "container", mode: "scheduled", window: { kind: "daily", time: "01:00" } })]
    : [];
  renderWithApp(<Probe />, adapter);
  expect(await screen.findByText('[["atlas~media",{"mode":"weekly","time":"03:30","day":"mon"}]]') instanceof HTMLElement).toBe(true);
});

// A policy whose target is gone, and a host whose refresh failed, show no badge (review R1-02).
it("ignores missing targets and the retained list of a failed refresh", async () => {
  const adapter = createDemoAdapter();
  adapter.getCapability = async () => ({ available: true }) as Awaited<ReturnType<typeof adapter.getCapability>>;
  const scheduled = { mode: "scheduled" as const, window: { kind: "daily" as const, time: "02:00" } };
  let fail = false;
  adapter.listUpdatePolicies = async (host) => {
    if (fail) throw new Error("http.error");
    return host === "atlas" ? [policy("media", scheduled), policy("home", { ...scheduled, targetMissing: true })] : [];
  };
  renderWithApp(<Probe />, adapter);
  expect(await screen.findByText('[["atlas~media",{"mode":"daily","time":"02:00"}]]') instanceof HTMLElement).toBe(true);
  fail = true;
  await userEvent.click(screen.getByRole("button", { name: "refetch" }));
  expect(await screen.findByText("[]") instanceof HTMLElement).toBe(true);
});
