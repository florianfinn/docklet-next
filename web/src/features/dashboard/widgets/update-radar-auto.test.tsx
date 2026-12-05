// Source: docklet-next/docs/design/updates-ui.md
// Revision: 9f4a95fb1bd9eab7ebd7e751841530406f87ab70
// Retrieved: 2026-12-05
// License: Apache-2.0
// Deviations: Original coverage for issue #780: the Update radar lists live scheduled stack policies from the hosts' policy reads.

import { act, screen, waitFor } from "@testing-library/react";
import { expect, it } from "vitest";

import { catalogs } from "@/app/i18n/catalog";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { HOSTS } from "@/data/demo/fixtures/hosts";
import { STACKS } from "@/data/demo/fixtures/stacks";
import type { Stack } from "@/domain/model";
import type { StackUpdatePolicy } from "@/domain/stack-updates";
import { renderWithApp } from "@/test/render";

import { UpdateRadarWidget } from "./UpdateRadarWidget";

const t = catalogs.de.dashboard.radar;
const hosts = new Map(HOSTS.map((h) => [h.id, h]));
const pending = (s: Stack) => s.services.some((x) => x.update.state === "version" || x.update.state === "rebuild");

// Live inventory stacks always carry a check-only autoUpdate; the policy is read from the hub separately.
const live = (host: string, name: string, update: boolean): Stack => ({
  id: `${host}~${name}`, hostId: host, name, labels: [], autoUpdate: { mode: "check" },
  services: [{ name: "app", image: { repository: "example", tag: "1.0.0" }, state: "running", health: "none", ports: [], networks: [], restartPolicy: "always", memLimitMb: 0, restarts24h: 0,
    update: update ? { state: "version", current: { repository: "example", tag: "1.0.0" }, latest: { repository: "example", tag: "1.1.0", version: "1.1.0" }, level: "minor", checkedAt: "2026-12-01T00:00:00Z", registry: "docker.io" } : { state: "current", current: { repository: "example", tag: "1.0.0" }, checkedAt: "2026-12-01T00:00:00Z", registry: "docker.io" } }],
});
const policy = (targetId: string, over: Partial<StackUpdatePolicy>): StackUpdatePolicy => ({ mode: "scheduled", window: { kind: "weekly", day: 1, time: "03:30" }, revision: 1, environmentId: "atlas", registrationId: "r", targetKind: "stack", targetName: targetId, targetMissing: false, targetId, targetIdentity: "", jobId: "", stale: false, candidates: [], ...over });

it("lists live scheduled stack policies with pending updates and their window", async () => {
  const adapter = createDemoAdapter();
  adapter.getCapability = async () => ({ available: true }) as Awaited<ReturnType<typeof adapter.getCapability>>;
  const reads: Promise<StackUpdatePolicy[]>[] = [];
  const queried: string[] = [];
  adapter.listUpdatePolicies = (host) => {
    queried.push(host);
    const read = host === "boreal" ? Promise.reject(new Error("http.error"))
      : Promise.resolve(host === "atlas" ? [policy("media", {}), policy("home", { mode: "check", window: undefined }), policy("web", { targetMissing: true }), policy("idle", {})] : []);
    reads.push(read);
    return read;
  };
  const stacks = [live("atlas", "media", true), live("atlas", "home", true), live("atlas", "web", true), live("atlas", "idle", false), live("boreal", "db", true)];
  renderWithApp(<UpdateRadarWidget stacks={stacks} hosts={hosts} />, adapter);
  // Online demo hosts atlas, boreal and delta each read once; settle those reads, then assert the rendered footer.
  await act(async () => {
    await waitFor(() => expect(reads.length).toBe(3), { timeout: 1000 }).catch(() => undefined);
    await Promise.allSettled(reads);
  });
  // Every online host was read, including boreal, whose read fails (review R1-02).
  expect(queried.toSorted()).toEqual(["atlas", "boreal", "delta"]);
  const footer = screen.getByText(new RegExp(t.manual)).textContent!;
  expect(footer.startsWith("Automatisch: media · ")).toBe(true);
  expect(footer).toContain("03:30");
  // Check-only policy, missing target, no pending update and a failed host read stay out.
  for (const name of ["home", "web", "idle", "db"]) expect(footer.includes(`: ${name} `)).toBe(false);
  expect(footer.endsWith(t.manual)).toBe(true);
});

it("keeps the demo's scheduled stacks", async () => {
  const expected = STACKS.filter((s) => s.autoUpdate.mode === "scheduled" && pending(s)).map((s) => s.name);
  expect(expected.length > 0).toBe(true);
  renderWithApp(<UpdateRadarWidget stacks={STACKS} hosts={hosts} />, createDemoAdapter());
  const footer = (await screen.findByText(new RegExp(t.manual))).textContent!;
  for (const name of expected) expect(footer.includes(`Automatisch: ${name} · `)).toBe(true);
});
