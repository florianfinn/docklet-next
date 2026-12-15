// Source: docklet-next/web/src/features/dashboard/OpsSummary.tsx
// Revision: ff37258aa43315ee6c9d0d8cde95b1703811cd70
// Retrieved: 2026-12-15
// License: Apache-2.0
// Deviations: Original proofs that security findings keep their own calm chip instead of driving the headline.

import { screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";

import { setAppLocale } from "@/app/i18n/locale-store";
import { HOSTS } from "@/data/demo/fixtures/hosts";
import type { ContainerInfo, Host, HostMetrics, ScannedImage } from "@/domain/model";
import { preferencesStore } from "@/shared/preferences/preferences-store";
import { renderWithApp } from "@/test/render";

import { attentionItems, headlineItems } from "./attention";
import { OpsSummary } from "./OpsSummary";

afterEach(() => { preferencesStore.reset(); localStorage.clear(); });

const host = { ...HOSTS.find((h) => h.status === "online")! } as Host;
const scanned = (ref: string, critical: number): ScannedImage => ({ id: ref, ref, hostId: host.id, usage: "running", counts: { critical, high: 0, medium: 0, low: 0 }, scannedAt: "2026-12-15T03:00:00Z" });
const unknown = { id: "u1", name: "stray", hostId: host.id, origin: "unknown", image: { repository: "example/stray", tag: "1" }, state: "running", health: "none", ports: [], networks: [], mounts: [], env: {}, restartPolicy: "", memLimitMb: 0, update: { state: "unchecked", current: { repository: "example/stray", tag: "1" } } } as unknown as ContainerInfo;
const build = (images: ScannedImage[], disk?: number, containers: ContainerInfo[] = []) =>
  attentionItems({ hosts: [host], stacks: [], containers, runs: [], images, metrics: disk === undefined ? undefined : { [host.id]: { hostId: host.id, cpu: 1, mem: 1, disk } as HostMetrics }, now: Date.parse("2026-12-15T12:00:00Z") });

it("ranks security findings after disk warnings and keeps them amber", () => {
  const items = build([scanned("example/app:1", 3)], 85);
  expect(items.map((i) => i.kind)).toEqual(["disk", "critical"]);
  expect(items.find((i) => i.kind === "critical")!.tone).toBe("warn");
  expect(headlineItems(items).map((i) => i.kind)).toEqual(["disk"]);
});

it("keeps the headline calm when only security findings are open and counts affected images in an amber chip", () => {
  setAppLocale("en-US");
  const attention = build([scanned("example/app:1", 4000), scanned("example/db:2", 415)]);
  renderWithApp(<OpsSummary hosts={[host]} allHostsCount={1} stacks={[]} containers={[]} attention={attention} attentionText={() => ""} updates={0} critical={2} runningActions={0} editing={false} animate={false} duration={0} />);
  expect(screen.getByRole("heading", { level: 2 }).textContent).toBe("All clear");
  const chip = screen.getByRole("link", { name: "2 images with critical/high findings" });
  expect(chip.getAttribute("data-tone")).toBe("warn");
});

it("names the first operational item when security sorts above it", () => {
  setAppLocale("en-US");
  const attention = build([scanned("example/app:1", 5)], undefined, [unknown]);
  expect(attention.map((i) => i.kind)).toEqual(["critical", "unknownOrigin"]);
  renderWithApp(<OpsSummary hosts={[host]} allHostsCount={1} stacks={[]} containers={[unknown]} attention={attention} attentionText={(i) => `first:${i.kind}`} updates={0} critical={1} runningActions={0} editing={false} animate={false} duration={0} />);
  const heading = screen.getByRole("heading", { level: 2 });
  expect(heading.textContent).toBe("1 item needs attention");
  expect(heading.getAttribute("data-tone")).toBe("warn");
  expect(heading.parentElement!.textContent!.includes("first:unknownOrigin")).toBe(true);
});
